"""Portrait AV event candidates. Mixed-track transients are not isolated effects."""
from contextlib import closing
import json, sqlite3, subprocess, re
from pathlib import Path
import numpy as np
from scipy.signal import find_peaks
from release_verified import checksum


def learn(cfg):
    db = Path(cfg.get("portrait_db") or Path(cfg["profile"]).with_suffix(".sqlite"))
    ref = Path(cfg["reference"])
    pin = checksum(ref)
    if pin != cfg["reference_sha256"]:
        raise ValueError("reference changed")
    def decode(*args):
        return subprocess.check_output(["ffmpeg","-v","error","-threads","2","-i",str(ref),*args,"-"])
    samples = np.frombuffer(decode("-ac","1","-ar","16000","-f","s16le"),"<i2")
    windows = np.lib.stride_tricks.sliding_window_view(samples,480)[::160]
    energy = np.vstack([np.abs(np.fft.rfft(x*np.hanning(480)))[:,2:210] for x in np.array_split(windows,100)])
    flux = np.maximum(0,np.diff(np.log1p(energy/500),axis=0)).mean(1)
    peaks = find_peaks(flux,height=np.percentile(flux,97),distance=18)[0]*10+25
    gray = np.frombuffer(decode("-vf","fps=30,scale=180:320,crop=144:80:18:144,format=gray","-f","rawvideo"),"u1").reshape(-1,80,144)
    mask = (gray>205)&(np.minimum(np.roll(gray,2,2),np.roll(gray,-2,2))<95)
    change = np.mean(mask[1:]!=mask[:-1],axis=(1,2))
    candidates = find_peaks(change,height=max(.022,np.percentile(change,95)),distance=9)[0]+1
    with closing(sqlite3.connect(db)) as con,con:
        cuts = [r[0] for r in con.execute("select start_ms from segments where pin=?",(pin,))]
        if not cuts or not len(peaks):
            raise ValueError("missing AV evidence")
        con.execute("create table if not exists av_events(pin text,kind text,ms integer,delta_ms integer,primary key(pin,kind,ms))")
        con.execute("delete from av_events where pin=?",(pin,))
        result={}
        for kind,times in [('cut',cuts),('text_region',[round(int(i)*1000/30) for i in candidates
                if min(abs(i/30*1000-c) for c in cuts)>200])]:
            offsets=[]
            for t in times:
                delta=int(peaks[np.argmin(abs(peaks-t))])-t
                con.execute("insert into av_events values(?,?,?,?)",(pin,kind,t,delta))
                if abs(delta)<=100:
                    offsets.append(delta)
            result[kind]=dict(count=len(times),near=len(offsets),median_ms=int(np.median(offsets)) if offsets else None)
        con.executemany("insert into av_events values(?,?,?,null)",[(pin,"mix_peak",int(t)) for t in peaks])
    return result


def bind_anchors(shots, anchors):
    """Use verified word times on first render as well as repair."""
    pending=set(anchors)
    for shot in shots:
        for a,b,text in shot["cues"]:
            key=str(a)
            if key not in pending or not shot.get("start",a)<=anchors[key][1]<shot.get("end",b):
                continue
            word,ms=anchors[key]
            if not word or word not in text or type(ms)!=int or not a<=ms<b:
                raise ValueError("invalid word anchor")
            shot.setdefault("word_anchors",{})[key]=[word,ms]
            pending.remove(key)
    if pending:
        raise ValueError("unknown caption clock")


def timeline(cfg, shots, layer_model=None):
    with closing(sqlite3.connect(Path(cfg.get("portrait_db") or Path(cfg["profile"]).with_suffix(".sqlite")))) as db,db:
        rows=db.execute("select kind,delta_ms from av_events where pin=? and abs(delta_ms)<=100",
                        (cfg["reference_sha256"],)).fetchall()
    offsets={}
    for kind in ("cut","text_region"):
        sample=[d for k,d in rows if k==kind]
        if not sample:
            raise ValueError("no AV anchors")
        offsets[kind]=int(np.clip(np.median(sample),-40,40))
    events=[]
    anchors={k:v for s in shots for k,v in s.get("word_anchors",{}).items()}
    seen=set()
    for shot in shots:
        for a,b,text in shot["cues"]:
            if a in seen:
                continue
            seen.add(a)
            hit=re.search(r'\d+(?:[.,]\d+)?(?:年|强|个|台|%|亿)?|AI|AGV|人等料|料等人|智能吊挂|制造成本',text)
            change=shot["start"]==a and (shot.get("component") or shot["layout"]=="circle")
            bound=anchors.get(str(a))
            if not hit and not change and not bound:
                continue
            sound="tap" if hit or bound else "swish"
            kind="text_region" if hit or bound else "cut"
            word,anchor=anchors.get(str(a),[hit.group() if hit else "",a])
            audible=not events or anchor-events[-1]["at"]>=1100
            events.append(dict(ms=a,end=b,word=hit.group() if hit else "",kind=kind,
                               at=anchor+offsets[kind],effect=sound if audible else None))
            if bound:
                events[-1].update(anchor=anchor,word=word)
    if layer_model:
        from portrait_layers import align_effects
        align_effects(events,layer_model)
    return events


def add_bgm(track, item):
    """Overlay a host-supplied, licensed PCM stem on the output frame clock."""
    from scipy.io import wavfile
    path = Path(item["path"])
    if (item.get("rights") not in ("licensed","owned","public_domain") or
            not item.get("source") or checksum(path) != item["sha256"]):
        raise ValueError("unverified music stem")
    hz, samples = wavfile.read(path)
    if hz != 48000 or samples.dtype != np.int16 or samples.ndim != 1:
        raise ValueError("expected 48k mono PCM16 music stem")
    a,b = item["start_frame"],item["end_frame"]
    offset = item.get("source_frame",0)
    db = item["gain_db"]
    if (any(type(n) is not int for n in (a,b,offset)) or offset<0 or
            not 0<=a<b<=len(track)//1600 or not -96<=db<=0):
        raise ValueError("invalid music span")
    music = samples[offset*1600:(offset+b-a)*1600].astype(float)
    if len(music) != (b-a)*1600:
        raise ValueError("short music stem")
    # Bound the fades to the selected excerpt, never extend or loop it.
    fade = min(len(music)//2,2400)
    music[:fade] *= np.linspace(0,1,fade)
    music[-fade:] *= np.linspace(1,0,fade)
    track[a*1600:b*1600] += music * 10**(db/20)


def mix(cfg, events, output):
    from scipy.io import wavfile
    rate,x=wavfile.read(cfg["audio"])
    if rate!=48000 or x.dtype!=np.int16 or x.ndim!=1:
        raise ValueError("expected 48k mono PCM16 master")
    track=x.astype(float)
    if cfg.get("bgm_track"):
        add_bgm(track,cfg["bgm_track"])
    for e in events:
        name=e["effect"]
        if not name:
            continue
        item=cfg["av_effects"][name]
        if checksum(Path(item["path"]))!=item["sha256"]:
            raise ValueError("changed effect")
        hz,y=wavfile.read(item["path"])
        if hz!=rate:
            raise ValueError("effect rate mismatch")
        y=y.astype(float)
        if y.ndim==2:
            y=y.mean(1)
        peak=int(np.argmax(abs(y)))
        if abs(y[peak])<1:
            raise ValueError("empty effect")
        # Learned times refer to the audible onset, legacy anchors to the peak.
        origin=int(np.flatnonzero(abs(y)>=.1*abs(y[peak]))[0]) if e.get("onset_sync") else peak
        left=e["at"]*48-origin
        i=max(0,left)
        j=min(len(x),left+len(y))
        if i>=j:
            raise ValueError("effect outside timeline")
        level=min(3900,max(1300,np.sqrt(np.mean(track[i:j]**2))*.95))
        track[i:j]+=y[i-left:j-left]*(level/abs(y[peak]))
    wavfile.write(output,rate,np.rint(track*min(1,32000/max(1,abs(track).max()))).astype(np.int16))
