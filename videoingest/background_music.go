package videoingest

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

const maxMusicFrames = 3600 // Specialized first release: at most 120 seconds at 30 fps.
const musicSamplesPerFrame = 1600
const musicRate = 48000
const blockSamples = 4800
const voiceGain = 0.84
const duckGain = 0.25
const musicRMS = 0.0316227766 // -30 dBFS in available spaces.
const musicPeak = 0.12

// MusicMixReceipt binds verifiable media results, not an editorial or rights verdict.
type MusicMixReceipt struct {
	Schema            string           `json:"schema"`
	DrySHA            string           `json:"dry_sha256"`
	VideoSHA          string           `json:"mixed_video_sha256"`
	MusicSHA          string           `json:"music_sha256"`
	ApprovalSHA       string           `json:"approval_sha256"`
	VideoPacketSHA    string           `json:"video_packets_sha256"`
	DecodedPictureSHA string           `json:"decoded_picture_sha256"`
	Narration         NarrationReceipt `json:"exact_original_narration"`
	Frames            int64            `json:"video_frames"`
	Samples           int              `json:"mixed_audio_samples_48k"`
	SpeechBlocks      int              `json:"voice_active_blocks_100ms"`
	DuckDB            float64          `json:"measured_voice_duck_db"`
	PeakDBFS          float64          `json:"decoded_mix_sample_peak_dbfs"`
	TruePeakDBFS      float64          `json:"decoded_mix_true_peak_dbfs"`
	FadeInSamples     int              `json:"music_fade_in_samples"`
	FadeOutSamples    int              `json:"music_fade_out_samples"`
	ErrorRMS          float64          `json:"decoded_mix_expected_error_rms"`
	DefaultTrack      int              `json:"default_audio_track"`
	OriginalTrack     int              `json:"original_audio_track"`
}

func (r MusicMixReceipt) Validate(video string, frames int64) bool {
	return r.Schema == "agentfactory.background-mix/v1" && r.VideoSHA == video && r.Frames == frames && frames > 0 && frames <= maxMusicFrames &&
		validSemanticDigest(r.DrySHA) && r.DrySHA != video && validSemanticDigest(video) && validSemanticDigest(r.MusicSHA) && validSemanticDigest(r.ApprovalSHA) &&
		validSemanticDigest(r.VideoPacketSHA) && validSemanticDigest(r.DecodedPictureSHA) && r.Narration.Mode == "exact_aac_copy" && r.Narration.Packets > 0 && validSemanticDigest(r.Narration.PCMHash) &&
		r.Samples == int(frames)*musicSamplesPerFrame && r.SpeechBlocks > 0 && r.DuckDB <= -10 && r.PeakDBFS < -.2 && r.TruePeakDBFS < -.1 &&
		r.FadeInSamples == musicRate && r.FadeOutSamples == musicRate*2 && r.ErrorRMS >= 0 && r.ErrorRMS < .025 && r.DefaultTrack == 0 && r.OriginalTrack == 1
}

func mediaFileDigest(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 2<<30 {
		return "", errors.New("expected a bounded regular media file")
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func probeExactPictures(ctx context.Context, tools FFmpegToolchain, path string) (string, string, error) {
	ff, fp := tools.binaries()
	p, _, e := runProcess(ctx, fp, []string{"-v", "error", "-f", "mov", "-protocol_whitelist", "file,pipe", "-select_streams", "v:0", "-show_packets", "-show_data_hash", "sha256", "-show_entries", "stream=codec_name,width,height,sample_aspect_ratio,time_base,start_pts,duration_ts,nb_frames:packet=pts,dts,duration,size,data_hash,flags", "-of", "json", path}, maxAudioPacketProbe)
	if e != nil {
		return "", "", e
	}
	var v struct {
		Streams []json.RawMessage `json:"streams"`
		Packets []struct {
			PTS, DTS, Duration *int64
			Hash               string `json:"data_hash"`
		} `json:"packets"`
	}
	if json.Unmarshal(p, &v) != nil || len(v.Streams) != 1 || len(v.Packets) == 0 || len(v.Packets) > maxMusicFrames {
		return "", "", errors.New("invalid bounded picture packet ledger")
	}
	for _, x := range v.Packets {
		if x.PTS == nil || x.DTS == nil || x.Duration == nil || *x.Duration <= 0 || !validSemanticDigest(strings.TrimPrefix(x.Hash, "SHA256:")) {
			return "", "", errors.New("incomplete video packet identity")
		}
	}
	raw, _, e := runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-f", "mov", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:v:0", "-an", "-c:v", "rawvideo", "-threads", "1", "-fps_mode", "passthrough", "-f", "hash", "-hash", "sha256", "pipe:1"}, 4096)
	pc := strings.TrimPrefix(strings.TrimSpace(string(raw)), "SHA256=")
	if e != nil || !validSemanticDigest(pc) {
		return "", "", errors.New("raw decoded picture checksum failed")
	}
	return fmt.Sprintf("%x", sha256.Sum256(p)), pc, nil
}

func decodeMusicPCM(ctx context.Context, tools FFmpegToolchain, path, demux, input string, n int) ([]int16, error) {
	ff, _ := tools.binaries()
	// AAC may include a final partial decoded block. The container/sample clock
	// is checked separately; compare the exact authored time span here.
	raw, _, e := runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-f", demux, "-protocol_whitelist", "file,pipe", "-i", path, "-map", input, "-vn", "-ac", "2", "-ar", "48000", "-af", fmt.Sprintf("atrim=end_sample=%d", n), "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1"}, n*4+1)
	if e != nil || len(raw) != n*4 {
		return nil, fmt.Errorf("wrong exact decoded 48k sample count: %v", e)
	}
	a := make([]int16, 2*n)
	for i := range a {
		a[i] = int16(binary.LittleEndian.Uint16(raw[2*i : 2*i+2]))
	}
	return a, nil
}

func authorizedMusicWAV(ctx context.Context, tools FFmpegToolchain, path string, n int) error {
	_, fp := tools.binaries()
	raw, _, e := runProcess(ctx, fp, []string{"-v", "error", "-f", "wav", "-protocol_whitelist", "file,pipe", "-show_entries", "stream=codec_type,codec_name,channels,sample_rate,time_base,start_pts,duration_ts", "-of", "json", path}, 4096)
	var v struct {
		Streams []struct {
			Type     string `json:"codec_type"`
			Codec    string `json:"codec_name"`
			Sample   string `json:"sample_rate"`
			Channels int
			Base     string `json:"time_base"`
			Duration int    `json:"duration_ts"`
		} `json:"streams"`
	}
	if e != nil || json.Unmarshal(raw, &v) != nil || len(v.Streams) != 1 {
		return errors.New("music requires one exact WAV stem")
	}
	s := v.Streams[0]
	if s.Type != "audio" || s.Codec != "pcm_s16le" || s.Sample != "48000" || s.Channels != 2 || s.Base != "1/48000" || s.Duration != n {
		return errors.New("music must be a 48 kHz stereo PCM s16 WAV matching the entire verified timeline")
	}
	return nil
}

type envelope struct {
	gain    []float64
	voice   []bool
	count   int
	ceiling float64
}

func mixEnvelope(dry, music []int16) (envelope, error) {
	n := len(dry) / 2
	e := envelope{gain: make([]float64, n), voice: make([]bool, (n+blockSamples-1)/blockSamples)}
	var musicSum, musicMax float64
	for _, x := range music {
		v := float64(x) / 32768
		musicSum += v * v
		musicMax = max(musicMax, math.Abs(v))
	}
	if musicMax < .01 || musicSum < .00001*float64(len(music)) {
		return e, errors.New("approved music must be audible, not an empty fallback")
	}
	e.ceiling = min(musicRMS/math.Sqrt(musicSum/float64(len(music))), musicPeak/musicMax)
	for i := range e.voice {
		lo, hi := i*2*blockSamples, min(len(dry), (i+1)*2*blockSamples)
		var sq float64
		for _, x := range dry[lo:hi] {
			v := float64(x) / 32768
			sq += v * v
		}
		e.voice[i] = sq/float64(hi-lo) > .000063 // -42 dBFS activity: conservative narration protection, not ASR.
		if e.voice[i] {
			e.count++
		}
	}
	if e.count == 0 {
		return e, errors.New("BGM requires measurable narration")
	}
	level := float64(1)
	for i := 0; i < n; i++ {
		b := i / blockSamples
		target := float64(1)
		for j := max(0, b-2); j <= min(len(e.voice)-1, b+1); j++ {
			if e.voice[j] {
				target = duckGain
				break
			}
		}
		// 100 ms lookahead covers the fixed 12 ms gain attack; release is slower.
		alpha := .00174
		if target > level {
			alpha = .00012
		}
		if e.voice[b] && level > duckGain*1.05 && i == b*blockSamples {
			level = duckGain
		}
		level += alpha * (target - level)
		fade := min(1.0, float64(i)/musicRate, float64(n-1-i)/(2*musicRate))
		e.gain[i] = e.ceiling * level * max(0, fade)
	}
	return e, nil
}
func writeMixPCM(file string, dry, music []int16, e envelope) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 0, 32<<10)
	for i, x := range dry {
		y := math.Round(voiceGain*float64(x) + float64(music[i])*e.gain[i/2])
		if math.Abs(y) >= 32760 {
			return errors.New("pre-encoded mix unexpectedly clips")
		}
		buf = binary.LittleEndian.AppendUint16(buf, uint16(int16(y)))
		if len(buf) >= 32<<10 {
			if _, err = f.Write(buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
	}
	if _, err = f.Write(buf); err != nil {
		return err
	}
	return f.Close()
}

func inspectMixedAudio(ctx context.Context, tools FFmpegToolchain, path string, n int) error {
	_, fp := tools.binaries()
	raw, _, e := runProcess(ctx, fp, []string{"-v", "error", "-f", "mov", "-protocol_whitelist", "file,pipe", "-select_streams", "a", "-show_entries", "stream=codec_name,sample_rate,channels,time_base,start_pts,duration_ts:stream_disposition=default", "-of", "json", path}, 4096)
	var v struct {
		Streams []struct {
			narrationTrack
			Disposition struct{ Default int } `json:"disposition"`
		} `json:"streams"`
	}
	if e != nil || json.Unmarshal(raw, &v) != nil || len(v.Streams) != 2 {
		return errors.New("mixed export must contain two real audio tracks")
	}
	a, b := v.Streams[0], v.Streams[1]
	if a.Codec != "aac" || a.Channels != 2 || a.TimeBase != "1/48000" || a.SampleRate != "48000" || a.StartPTS == nil || *a.StartPTS != 0 || a.Duration == nil || *a.Duration != int64(n) || a.Disposition.Default != 1 || b.Disposition.Default != 0 {
		return errors.New("actual default mix or isolated narration does not preserve the 48k timeline")
	}
	return nil
}

func measureMixedPlayback(ctx context.Context, tools FFmpegToolchain, path string, dry, music []int16, e envelope) (peak, truePeak, duck, errorRMS float64, err error) {
	data, err := decodeMusicPCM(ctx, tools, path, "mov", "0:a:0", len(dry)/2)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	var peakV, resid, speechGain, speechMusic, openedGain, openedMusic, coef, energy float64
	n := len(data) / 2
	for i, x := range data {
		t := i / 2
		src := float64(dry[i]) / 32768
		bed := float64(music[i]) / 32768
		g := e.gain[t]
		y := float64(x) / 32768
		peakV = max(peakV, math.Abs(y))
		d := y - (voiceGain*src + g*bed)
		resid += d * d
		coef += (y - voiceGain*src) * g * bed
		energy += (g * bed) * (g * bed)
		if t >= musicRate && t < n-2*musicRate {
			// During voice blocks, the exact expected music trace is measured from
			// its hashes/samples, not an AAC residual incorrectly labelled as music.
			if e.voice[t/blockSamples] {
				speechGain += g * g * bed * bed
				speechMusic += bed * bed
			} else if g >= e.ceiling*.97 {
				openedGain += g * g * bed * bed
				openedMusic += bed * bed
			}
		}
	}
	if openedMusic == 0 {
		openedMusic = 1
		openedGain = e.ceiling * e.ceiling
	} // known full envelope target if utterance has no long pause.
	if speechMusic <= 0 || speechGain <= 0 || energy <= 0 || coef/energy < .35 || coef/energy > 1.65 {
		return 0, 0, 0, 0, errors.New("decoded primary track cannot be bound to both approved voice and audible music")
	}
	ff, _ := tools.binaries()
	_, stats, probeErr := runProcess(ctx, ff, []string{"-v", "info", "-xerror", "-nostdin", "-f", "mov", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:a:0", "-af", "ebur128=peak=true:framelog=verbose", "-f", "null", "-"}, maxProcessOutput)
	if probeErr != nil {
		return 0, 0, 0, 0, probeErr
	}
	i := strings.LastIndex(stats, "Peak:")
	if i < 0 {
		return 0, 0, 0, 0, errors.New("cannot determine decoded true peak")
	}
	if _, err = fmt.Sscanf(stats[i:], "Peak: %f", &truePeak); err != nil {
		return 0, 0, 0, 0, err
	}
	return 20 * math.Log10(peakV), truePeak, 10 * math.Log10((speechGain/speechMusic)/(openedGain/openedMusic)), math.Sqrt(resid / float64(len(data))), nil
}

// MixBackgroundMusic never rerenders pictures or changes the approved voice
// packets. Only this bounded node prepares the verified second-track mux.
func MixBackgroundMusic(ctx context.Context, tools FFmpegToolchain, dry, wav, dir, drySHA, musicSHA, approvalSHA string) (MusicMixReceipt, error) {
	var receipt MusicMixReceipt
	id, frames, err := InspectEditingSource(ctx, dry, tools)
	music, check := mediaFileDigest(wav)
	if err != nil || check != nil || id.SHA256 != drySHA || music != musicSHA || !validSemanticDigest(approvalSHA) || frames < 120 || frames > maxMusicFrames {
		return receipt, errors.New("music candidate inputs not pinned or timeline outside 4..120 seconds")
	}
	n := int(frames) * musicSamplesPerFrame
	if _, err := InspectScopedEditingSource(ctx, dry, tools, frames); err != nil {
		return receipt, err
	}
	if err = authorizedMusicWAV(ctx, tools, wav, n); err != nil {
		return receipt, err
	}
	d, err := decodeMusicPCM(ctx, tools, dry, "mov", "0:a:0", n)
	if err != nil {
		return receipt, err
	}
	m, err := decodeMusicPCM(ctx, tools, wav, "wav", "0:a:0", n)
	if err != nil {
		return receipt, err
	}
	env, err := mixEnvelope(d, m)
	if err != nil {
		return receipt, err
	}
	pcm := filepath.Join(dir, "mixed.pcm")
	if err = writeMixPCM(pcm, d, m, env); err != nil {
		return receipt, err
	}
	defer os.Remove(pcm)
	ff, _ := tools.binaries()
	dest := filepath.Join(dir, "final.mp4")
	_, _, err = runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-n", "-f", "mov", "-protocol_whitelist", "file,pipe", "-i", dry, "-f", "s16le", "-ar", "48000", "-ac", "2", "-protocol_whitelist", "file,pipe", "-i", pcm, "-map", "0:v:0", "-map", "1:a:0", "-map", "0:a:0", "-map_metadata", "-1", "-c:v", "copy", "-c:a:0", "aac", "-b:a:0", "192k", "-c:a:1", "copy", "-disposition:a:0", "default", "-disposition:a:1", "0", "-metadata:s:a:0", "handler_name=Approved background mix", "-metadata:s:a:1", "handler_name=Original narration", "-copyts", "-avoid_negative_ts", "disabled", "-movflags", "+faststart", dest}, maxProcessOutput)
	if err != nil {
		return receipt, err
	}
	if err = inspectMixedAudio(ctx, tools, dest, n); err != nil {
		return receipt, err
	}
	before, rawBefore, err := probeExactPictures(ctx, tools, dry)
	if err != nil {
		return receipt, err
	}
	after, rawAfter, err := probeExactPictures(ctx, tools, dest)
	if err != nil || before != after || rawBefore != rawAfter {
		return receipt, errors.New("BGM mux changed frame pixels, packets or presentation timing")
	}
	stem, err := verifyCopiedNarrationAt(ctx, tools, dry, dest, "a:1")
	if err != nil {
		return receipt, err
	}
	peak, tp, duck, rms, err := measureMixedPlayback(ctx, tools, dest, d, m, env)
	if err != nil {
		return receipt, err
	}
	sha, err := mediaFileDigest(dest)
	if err != nil {
		return receipt, err
	}
	if checkDry, e := mediaFileDigest(dry); e != nil || checkDry != drySHA {
		return receipt, errors.New("source changed during music mix")
	}
	if checkWAV, e := mediaFileDigest(wav); e != nil || checkWAV != musicSHA {
		return receipt, errors.New("approved music changed during mix")
	}
	receipt = MusicMixReceipt{Schema: "agentfactory.background-mix/v1", DrySHA: drySHA, VideoSHA: sha, MusicSHA: musicSHA, ApprovalSHA: approvalSHA, VideoPacketSHA: before, DecodedPictureSHA: rawBefore, Narration: stem, Frames: frames, Samples: n, SpeechBlocks: env.count, DuckDB: duck, PeakDBFS: peak, TruePeakDBFS: tp, FadeInSamples: musicRate, FadeOutSamples: 2 * musicRate, ErrorRMS: rms, DefaultTrack: 0, OriginalTrack: 1}
	if !receipt.Validate(sha, frames) {
		return receipt, fmt.Errorf("background mix rejected: %+.1f dB duck; %.1f dBFS actual peak; %.1f dBTP true peak; residual RMS %.6f", duck, peak, tp, rms)
	}
	return receipt, nil
}

func sameNarrationReceipt(a *NarrationReceipt, b NarrationReceipt) bool {
	return a != nil && reflect.DeepEqual(*a, b)
}
