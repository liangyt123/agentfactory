"""Independent decoded-pixel checks. Does not prove semantic or aesthetic quality."""
import cv2
import numpy as np
from director_cache import sha, frame, require, read, transition_caption_windows
import director_render as r


def feature_tools():
    sift = cv2.SIFT_create(nfeatures=450)
    bf = cv2.BFMatcher()

    def feat(im):
        require(im is not None, 'invalid sample image')
        h, w = im.shape[:2]
        scale = min(1., 720/max(h,w))
        if scale < 1:
            im = cv2.resize(im,(round(w*scale),round(h*scale)))
        return sift.detectAndCompute(cv2.cvtColor(im,cv2.COLOR_BGR2GRAY),None)

    def compare(a,b):
        ka,da=a; kb,db=b
        if da is None or db is None or len(db)<2:
            return 0,0
        matches=[pair[0] for pair in bf.knnMatch(da,db,k=2) if len(pair)==2 and pair[0].distance<.75*pair[1].distance]
        if len(matches)<4:
            return len(matches),0
        _,mask=cv2.findHomography(np.float32([ka[x.queryIdx].pt for x in matches]),np.float32([kb[x.trainIdx].pt for x in matches]),cv2.RANSAC,4)
        return len(matches),int(mask.sum()) if mask is not None else 0

    return feat, compare


def glyph_coverage(img, mask):
    bright = (img[810:910].min(axis=2) > 175).astype(np.uint8)
    bright = cv2.dilate(bright, np.ones((3, 3), np.uint8))
    return round(float(bright[mask].mean()) if mask.any() else 0, 4)


def transition_caption_audit(plan, cues, video, font):
    # Use the same glyph shape contract, but decode actual output independently.
    # Not OCR: bright background can cause a false positive.
    from pathlib import Path
    r.W, r.FONT = plan['width'], Path(font)
    windows = transition_caption_windows(plan, cues)
    before = sha(video)
    cap = cv2.VideoCapture(str(video))
    records = []
    last = -2
    mask_id, mask = None, None
    try:
        for shot, rows in windows.items():
            samples = []
            for f, cue in rows:
                if f != last + 1:
                    require(cap.set(cv2.CAP_PROP_POS_FRAMES, f), 'transition frame seek failed')
                ok, img = cap.read()
                require(ok and img.shape == (plan['height'], plan['width'], 3), 'transition frame decode failed')
                if cue != mask_id:
                    rgb, alpha = r.overlay(cues[cue - 1]['text'])
                    mask = (alpha[:, :, 0] > .8) & (rgb.min(axis=2) > 235)
                    mask_id = cue
                samples.append(dict(frame=f, cue=cue, white_pixel_coverage=glyph_coverage(img, mask)))
                last = f
            records.append(dict(shot=shot, samples=samples))
    finally:
        cap.release()
    require(sha(video) == before, 'video changed during transition audit')
    return records


def audit(plan, source, captions, video):
    p = r.P
    cues = read(captions)['cues']
    shot_samples = {}
    cue_samples = {}
    for i, shot in enumerate(p['shots']):
        n = shot['end'] - shot['start']
        f = shot['start'] + n // 2
        if n > 20:
            f = max(f, shot['start'] + 10)
        shot_samples[f] = i
    for i, c in enumerate(cues):
        cue_samples[(frame(c['start_ms']) + frame(c['end_ms']) - 1)//2] = i
    feat, compare = feature_tools()
    assets={k:feat(cv2.imread(str(r.R/a['path']))) for k,a in p['assets'].items()}
    src=cv2.VideoCapture(str(source)); cap=cv2.VideoCapture(str(video))
    results=[]; texts=[]
    try:
        for f in sorted(set(shot_samples)|set(cue_samples)):
            require(cap.set(cv2.CAP_PROP_POS_FRAMES,f),'sample seek failed')
            ok,img=cap.read(); require(ok,'sample decode failed')
            if f in shot_samples:
                i=shot_samples[f]; s=p['shots'][i]; k=s['mode'].removesuffix('_pip')
                if k=='person':
                    require(src.set(cv2.CAP_PROP_POS_FRAMES,f),'source sample seek failed')
                    ok,orig=src.read(); require(ok,'source sample decode failed'); target=feat(orig)
                else:
                    target=assets[k]
                matches,inliers=compare(target,feat(img[:740]))
                results.append(dict(shot=i+1,frame=f,mode=s['mode'],matches=matches,inliers=inliers,status='matched' if inliers>=8 else 'review_required'))
            if f in cue_samples:
                i=cue_samples[f]; rgb,alpha=r.overlay(cues[i]['text'])
                mask=(alpha[:,:,0]>.8)&(rgb.min(axis=2)>235)
                bright=(img[810:910].min(axis=2)>175).astype(np.uint8)
                bright=cv2.dilate(bright,np.ones((3,3),np.uint8))
                coverage=round(float(bright[mask].mean()) if mask.any() else 0,4)
                texts.append(dict(cue=i+1,frame=f,white_pixel_coverage=coverage,status='matched' if coverage>=.85 else 'review_required'))
    finally:
        src.release(); cap.release()
    windows = transition_caption_audit(p, cues, video, r.FONT)
    return dict(schema='agentfactory.experimental.actual-frame-audit/v1',video_sha256=sha(video),plan_sha256=sha(plan),shots=results,captions=texts,transition_captions=windows,
        limitations=['Single midpoint per shot/caption plus every active-caption transition frame. SIFT is not semantic verification. Glyph coverage is not independent OCR.'])
