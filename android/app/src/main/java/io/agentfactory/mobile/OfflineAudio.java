package io.agentfactory.mobile;

import android.content.Context;
import android.media.AudioFormat;
import android.media.MediaCodec;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.net.Uri;
import android.os.SystemClock;
import android.util.AtomicFile;
import java.io.BufferedOutputStream;
import java.io.DataInputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.Arrays;

/** Decode the selected document to bounded, time-aligned mono PCM for offline ASR. */
final class OfflineAudio {
    static final int SAMPLE_RATE = 16000;
    private static final int MAX_SECONDS = 1800;
    private static final long MAX_SAMPLES = (long) SAMPLE_RATE * MAX_SECONDS;
    static final long MAX_WAV_BYTES = 44 + 2 * MAX_SAMPLES;
    private static final long STALL_MS = 20_000;
    private static final long TIMEOUT_MS = 300_000;

    private OfflineAudio() {}

    // AtomicFile is not itself a lock. Serialize writers even across Activity recreation.
    static synchronized long prepare(Context context, Uri source, File destination) throws IOException {
        AtomicFile target = new AtomicFile(destination);
        FileOutputStream raw = null;
        try {
            raw = target.startWrite();
            BufferedOutputStream out = new BufferedOutputStream(raw, 64 * 1024);
            out.write(new byte[44]);
            long samples = decode(context, source, out);
            if (samples == 0) throw new IOException("音轨没有可解码的样本");
            out.flush();
            raw.getChannel().position(0);
            raw.write(header(samples));
            target.finishWrite(raw);
            raw = null;
            return samples;
        } finally {
            if (raw != null) target.failWrite(raw);
        }
    }

    private static long decode(Context context, Uri source, OutputStream out) throws IOException {
        MediaExtractor extractor = new MediaExtractor();
        MediaCodec decoder = null;
        try {
            extractor.setDataSource(context, source, null);
            MediaFormat format = null;
            for (int i = 0; i < extractor.getTrackCount(); i++) {
                MediaFormat track = extractor.getTrackFormat(i);
                String mime = track.getString(MediaFormat.KEY_MIME);
                if (mime != null && mime.startsWith("audio/")) {
                    format = track;
                    extractor.selectTrack(i);
                    break;
                }
            }
            if (format == null) throw new IOException("素材没有音轨");
            if (format.containsKey(MediaFormat.KEY_DURATION)
                    && format.getLong(MediaFormat.KEY_DURATION) > MAX_SECONDS * 1_000_000L)
                throw new IOException("离线识别音频超过 30 分钟");
            decoder = MediaCodec.createDecoderByType(format.getString(MediaFormat.KEY_MIME));
            decoder.configure(format, null, null, 0);
            decoder.start();

            MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
            PcmWriter pcm = null;
            boolean inputEnded = false, outputEnded = false;
            long start = SystemClock.elapsedRealtime(), progress = start;
            while (!outputEnded) {
                long now = SystemClock.elapsedRealtime();
                if (Thread.currentThread().isInterrupted()) throw new IOException("音频解码已取消");
                if (now - start > TIMEOUT_MS || now - progress > STALL_MS)
                    throw new IOException("音频解码超时");
                if (!inputEnded) {
                    int index = decoder.dequeueInputBuffer(10_000);
                    if (index >= 0) {
                        ByteBuffer buffer = decoder.getInputBuffer(index);
                        if (buffer == null) throw new IOException("无法取得解码输入缓冲区");
                        buffer.clear();
                        long size = extractor.getSampleSize();
                        if (size < 0) {
                            decoder.queueInputBuffer(index, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM);
                            inputEnded = true;
                        } else {
                            int flags = extractor.getSampleFlags();
                            if ((flags & (MediaExtractor.SAMPLE_FLAG_ENCRYPTED | MediaExtractor.SAMPLE_FLAG_PARTIAL_FRAME)) != 0)
                                throw new IOException("不支持加密或不完整的音频样本");
                            if (size > buffer.capacity()) throw new IOException("音频样本超过解码缓冲区");
                            int read = extractor.readSampleData(buffer, 0);
                            if (read != size) throw new IOException("音频样本读取不完整");
                            decoder.queueInputBuffer(index, 0, read, extractor.getSampleTime(), 0);
                            extractor.advance();
                        }
                        progress = SystemClock.elapsedRealtime();
                    }
                }
                int index = decoder.dequeueOutputBuffer(info, 10_000);
                if (index == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    MediaFormat decoded = decoder.getOutputFormat();
                    int rate = decoded.getInteger(MediaFormat.KEY_SAMPLE_RATE);
                    int channels = decoded.getInteger(MediaFormat.KEY_CHANNEL_COUNT);
                    int encoding = decoded.containsKey(MediaFormat.KEY_PCM_ENCODING)
                            ? decoded.getInteger(MediaFormat.KEY_PCM_ENCODING) : AudioFormat.ENCODING_PCM_16BIT;
                    if (encoding != AudioFormat.ENCODING_PCM_16BIT || rate < 8000 || rate > 192000
                            || channels < 1 || channels > 8)
                        throw new IOException("不支持的解码 PCM 格式");
                    if (pcm == null) pcm = new PcmWriter(out, rate, channels);
                    else if (pcm.rate != rate || pcm.channels != channels)
                        throw new IOException("音轨中途改变 PCM 格式");
                    progress = SystemClock.elapsedRealtime();
                } else if (index >= 0) {
                    try {
                        if (info.size > 0 && (info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) == 0) {
                            if (pcm == null) throw new IOException("解码器未报告 PCM 格式");
                            ByteBuffer buffer = decoder.getOutputBuffer(index);
                            if (buffer == null) throw new IOException("无法取得解码输出缓冲区");
                            buffer.clear();
                            if (info.offset < 0 || info.size < 0 || (long) info.offset + info.size > buffer.capacity())
                                throw new IOException("解码器返回无效缓冲区范围");
                            buffer.position(info.offset);
                            buffer.limit(info.offset + info.size);
                            pcm.accept(buffer.order(ByteOrder.nativeOrder()), info.presentationTimeUs);
                        }
                        outputEnded = (info.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0;
                        progress = SystemClock.elapsedRealtime();
                    } finally {
                        decoder.releaseOutputBuffer(index, false);
                    }
                }
            }
            if (pcm == null || pcm.decodedFrames == 0) throw new IOException("音轨没有可解码的样本");
            return pcm.samples;
        } finally {
            try {
                if (decoder != null) decoder.release();
            } finally {
                extractor.release();
            }
        }
    }

    static void verify(File wave, long samples) throws IOException {
        if (samples < 1 || samples > MAX_SAMPLES || wave.length() != 44 + 2 * samples) {
            throw new IOException("已保存的识别音频长度异常");
        }
        byte[] actual = new byte[44];
        try (DataInputStream input = new DataInputStream(new FileInputStream(wave))) {
            input.readFully(actual);
        }
        if (!Arrays.equals(actual, header(samples))) {
            throw new IOException("已保存的识别音频不是 16 kHz 单声道 PCM16");
        }
    }

    private static byte[] header(long samples) {
        int bytes = (int) (samples * 2);
        ByteBuffer header = ByteBuffer.allocate(44).order(ByteOrder.LITTLE_ENDIAN);
        header.putInt(0x46464952).putInt(bytes + 36).putInt(0x45564157);
        header.putInt(0x20746d66).putInt(16).putShort((short) 1).putShort((short) 1);
        header.putInt(SAMPLE_RATE).putInt(SAMPLE_RATE * 2).putShort((short) 2).putShort((short) 16);
        header.putInt(0x61746164).putInt(bytes);
        return header.array();
    }

    private static final class PcmWriter {
        final OutputStream out;
        final int rate, channels;
        long timelineFrames, decodedFrames, samples, sum;
        int weight;

        PcmWriter(OutputStream out, int rate, int channels) {
            this.out = out;
            this.rate = rate;
            this.channels = channels;
        }

        void accept(ByteBuffer input, long ptsUs) throws IOException {
            int frameBytes = channels * 2;
            if (input.remaining() % frameBytes != 0) throw new IOException("PCM 帧不完整");
            if (ptsUs < -1_000_000L || ptsUs > MAX_SECONDS * 1_000_000L)
                throw new IOException("音频时间戳超出范围");
            long position = Math.round(ptsUs * (double) rate / 1_000_000);
            long delta = position - timelineFrames;
            // Container timestamps can round to milliseconds; do not insert a gap for rounding noise.
            if (decodedFrames != 0 && Math.abs(delta) <= Math.max(1, rate / 500)) delta = 0;
            while (delta > 0) {
                writeFrame(0);
                delta--;
            }
            int frames = input.remaining() / frameBytes;
            int skip = (int) Math.min(frames, Math.max(0, -delta));
            input.position(input.position() + skip * frameBytes);
            for (int i = skip; i < frames; i++) {
                int mixed = 0;
                for (int ch = 0; ch < channels; ch++) mixed += input.getShort();
                writeFrame(mixed / channels);
                decodedFrames++;
            }
        }

        // Rational box integration: stream across decoder blocks without per-block rate rounding
        // or allocating an entire source clip in RAM. Preserve elapsed time to one target sample.
        private void writeFrame(int value) throws IOException {
            if (timelineFrames >= (long) rate * MAX_SECONDS)
                throw new IOException("离线识别音频超过 30 分钟");
            timelineFrames++;
            int remaining = SAMPLE_RATE;
            while (remaining > 0) {
                int take = Math.min(remaining, rate - weight);
                sum += (long) value * take;
                weight += take;
                remaining -= take;
                if (weight == rate) {
                    if (samples >= MAX_SAMPLES) throw new IOException("离线识别音频超过 30 分钟");
                    int sample = (int) (sum / rate);
                    out.write(sample & 0xff);
                    out.write((sample >>> 8) & 0xff);
                    samples++;
                    sum = 0;
                    weight = 0;
                }
            }
        }
    }
}
