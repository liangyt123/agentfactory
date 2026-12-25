import unittest
from unittest.mock import patch
from pathlib import Path
import numpy as np

from portrait_hf import audit_frames, compile_html, spans


class PortraitTimeline(unittest.TestCase):
    def test_sources_stay_in_scope(self):
        asset=dict(author="A. Name",license="CC BY 4.0",credit="行业影像 · A. Name")
        shot=dict(start=0,end=500,layout="split",asset=asset,
                  cues=[[0,500,"智能排产"]],graphic_cues=[[0,"急单优先"]])
        for key in ("credit","author"):
            doc,tracks=compile_html(dict(shots=[shot]),(720,1280),15)
            self.assertNotIn("A. Name",doc)
            self.assertFalse(any(c["track"]==8 for c in tracks))
            self.assertIn("智能排产",doc)
            self.assertIn("急单优先",doc)
            asset.pop(key)
        asset["requires_on_screen_credit"]=True
        with self.assertRaisesRegex(ValueError,"replace asset"):
            compile_html(dict(shots=[shot]),(720,1280),15)
        asset.clear()
        for text in ("素材来源：平台","行业影像 · Mixkit","草稿","视频来源: 官网"):
            shot["graphic_cues"]=[[0,text]]
            with self.assertRaisesRegex(ValueError,"source or draft"):
                compile_html(dict(shots=[shot]),(720,1280),15)

    def test_number_lifetime(self):
        shot = dict(start=0, end=2566, layout="dark",
                    cues=[[0,1266,"中国企业500强"],[1266,2433,"世界品牌500强"]])
        doc, tracks = compile_html(dict(shots=[shot]), (720,1280),77)
        self.assertEqual([(c["start"],c["end"]) for c in tracks if c["track"]>=20],
                         [(0,77),(38,77)])
        self.assertIn("世界品牌",doc)
        self.assertNotIn("世界品牌500强",doc)

    def test_gap_rejected(self):
        with self.assertRaisesRegex(ValueError,"gap"):
            list(spans([dict(start=34,end=500,layout="host")],15))

    def test_subtitle_text_is_data(self):
        shot = dict(start=0,end=500,layout="host",cues=[[0,500,"</div><script>bad()"]])
        doc,_ = compile_html(dict(shots=[shot]),(720,1280),15)
        self.assertNotIn("<script>bad()",doc)

    @patch("portrait_hf.verify_frames")
    @patch("portrait_hf.sp.check_output")
    def test_flash_black_and_cut(self,read,_):
        shots=[dict(start=0,end=667,layout="host"),dict(start=667,end=1000,layout="split")]
        pixels=np.full((30,84,48),70,dtype="u1")
        pixels[20:]=180
        def run():
            read.return_value=pixels.tobytes()
            return audit_frames(Path("sample"),shots,30)
        self.assertEqual(run()["decoded"],30)
        pixels[16:20]=101
        with self.assertRaisesRegex(ValueError,"flash"):
            run()
        pixels[16:20]=160
        with self.assertRaisesRegex(ValueError,"unplanned"):
            run()
        pixels[16]=0
        with self.assertRaisesRegex(ValueError,"black"):
            run()

    def test_music_stem_cannot_escape_its_track(self):
        from portrait_av import add_bgm
        from release_verified import checksum
        from scipy.io import wavfile
        import tempfile
        with tempfile.TemporaryDirectory() as tmp:
            path=Path(tmp)/"silence.wav"
            wavfile.write(path,48000,np.zeros(3200,dtype="i2"))
            item=dict(path=path,sha256=checksum(path),source="fixture",rights="owned",
                      start_frame=2,end_frame=4,gain_db=-12)
            track=np.zeros(8000)
            add_bgm(track,item)
            self.assertFalse(track.any())
            with self.assertRaisesRegex(ValueError,"short music"):
                add_bgm(track,dict(item,end_frame=5))
            with self.assertRaisesRegex(ValueError,"unverified"):
                add_bgm(track,dict(item,sha256="wrong"))

    def test_hanging_component_even_encoded_size(self):
        import tempfile
        import subprocess
        from portrait_hf import prepare
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            source=root/"input.mp4"
            subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i",
                            "testsrc2=size=90x160:duration=0.2:rate=30",source],check=True)
            shot=dict(start=0,end=200,component="hang",layout="diagram_host")
            prepare(root,dict(host=source),dict(shots=[shot]),(720,1280),"",0,6)
            self.assertTrue((root/".portrait-layers").is_dir())
            self.assertTrue((root/"layer0.mp4").stat().st_size)

    @patch("portrait_hf.sp.check_output")
    def test_source_motion_requires_matching_pixels_and_stable_presenter(self,read):
        from portrait_hf import source_motion
        shots=[dict(start=0,end=500,layout="split",asset={"sha256":"fixture"})]
        frames=np.full((15,84,48),90,dtype="u1")
        frames[9:,:37]=170
        read.return_value=frames[8:15,:37].tobytes()
        self.assertTrue(source_motion(Path("."),shots,frames,9,15))
        frames[10,40:]=5
        self.assertFalse(source_motion(Path("."),shots,frames,9,15))
        frames[10,40:]=90
        frames[11,:37]=55
        self.assertFalse(source_motion(Path("."),shots,frames,9,15))

    @patch("portrait_hf.sp.check_output")
    def test_circle_excludes_global_flash_and_wrong_inset(self,read):
        from portrait_hf import source_motion
        shots=[dict(start=0,end=500,layout="circle",asset={"sha256":"fixture"})]
        frames=np.full((15,84,48),90,dtype="u1")
        frames[9:,:50,:24]=170
        read.return_value=frames[8:15].tobytes()
        self.assertTrue(source_motion(Path("."),shots,frames,9,15))
        frames[10,14:21,35:41]=5
        self.assertFalse(source_motion(Path("."),shots,frames,9,15))
        frames[10]=245
        frames[10,14:21,35:41]=90
        read.return_value=frames[8:15].tobytes()
        self.assertFalse(source_motion(Path("."),shots,frames,9,15))
