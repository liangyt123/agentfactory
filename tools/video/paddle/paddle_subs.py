"""PP-OCRv4 CPU subtitle detection and recognition. See README for inputs."""

import cv2, numpy as np
from pathlib import Path
import paddle.inference as pi

cv2.setNumThreads(1)


class Network:
    def __init__(self, root, kind):
        base = Path(root) / f"ch_PP-OCRv4_{kind}_infer" / "inference"
        cfg = pi.Config(str(base) + ".pdmodel", str(base) + ".pdiparams")
        cfg.disable_gpu()
        cfg.disable_glog_info()
        cfg.set_cpu_math_library_num_threads(1)
        cfg.enable_mkldnn()
        cfg.set_mkldnn_cache_capacity(20)
        self.p = pi.create_predictor(cfg)

    def __call__(self, x):
        ip = self.p.get_input_handle(self.p.get_input_names()[0])
        ip.copy_from_cpu(
            np.ascontiguousarray(x.transpose(2, 0, 1)[None], dtype="float32")
        )
        self.p.run()
        return self.p.get_output_handle(self.p.get_output_names()[0]).copy_to_cpu()[0]


class PaddleSubs:
    def __init__(self, root):
        self.det = Network(root, "det")
        self.rec = Network(root, "rec")
        self.keys = (
            [""]
            + (Path(root) / "keys.txt").read_text(encoding="utf8").splitlines()
            + [" "]
        )

    def recognize(self, img):
        h, w = img.shape[:2]
        W = max(16, int(w * 48 / h))
        x = cv2.resize(img, (W, 48)).astype("f") / 127.5 - 1
        logits = self.rec(x)
        assert len(self.keys) == logits.shape[-1]
        ids = logits.argmax(1)
        keep = (ids != 0) & (ids != np.roll(ids, 1))
        keep[0] = ids[0] != 0
        return "".join(self.keys[k] for k in ids[keep]), (
            float(logits.max(1)[keep].mean()) if keep.any() else 0.0
        )

    def infer(self, img, shape=(384, 96)):
        h, w = img.shape[:2]
        x = cv2.resize(img, shape).astype("f") / 255
        prob = self.det((x - [0.485, 0.456, 0.406]) / [0.229, 0.224, 0.225])[0]
        boxes = []
        for cnt in cv2.findContours(
            np.uint8(prob > 0.3), cv2.RETR_EXTERNAL, cv2.CHAIN_APPROX_SIMPLE
        )[0]:
            l, t, b, d = cv2.boundingRect(cnt)
            if b < 12 or d < 5:
                continue
            pad = int(b * d * 0.8 / (b + d))
            l1 = max(0, round((l - pad) * w / shape[0]))
            t1 = max(0, round((t - pad) * h / shape[1]))
            r1 = min(w, round((l + b + pad) * w / shape[0]))
            b1 = min(h, round((t + d + pad) * h / shape[1]))
            text, score = self.recognize(img[t1:b1, l1:r1])
            if text:
                boxes.append((l1, t1, r1, b1, text, score))
        return sorted(boxes)
