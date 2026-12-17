import importlib.util
import unittest
from pathlib import Path
spec=importlib.util.spec_from_file_location('hf',Path(__file__).with_name('director_hf_route.py'))
hf=importlib.util.module_from_spec(spec);spec.loader.exec_module(hf)
class TestHyperFramesRoute(unittest.TestCase):
    def test_compiler(self):
        s=dict(start=100,end=244,switch=171,scene='compute_flash',title='<script>untrusted</script>',captions=[dict(start=100,text='a & b'),dict(start=171,text='c')])
        h=hf.compile_html(s)
        self.assertIn('&lt;script&gt;untrusted&lt;/script&gt;',h)
        self.assertIn('a &amp; b',h)
        self.assertIn('data-start="2.366666"',h)
        self.assertIn('window.__timelines.root=tl',h)
        self.assertNotIn('https://',h)
        self.assertIn('muted playsinline',h)
        s['scene']='wafer_expansion';h=hf.compile_html(s)
        self.assertIn('下游订单<span>→</span>扩产投入',h)
        self.assertNotIn('晶圆<span>→</span>芯片',h)
    def test_frame_grid(self):
        self.assertEqual(hf.seconds(144),'4.800000')
        self.assertEqual(hf.seconds(1),'0.033333')

class TestAuthoredProgram(unittest.TestCase):
    def scene(self):
        return dict(start=100,end=244,switch=171,title='title',captions=[dict(start=100,text='a & b'),dict(start=171,text='c')],hf_program=dict(background='dark',layers=[dict(kind='image',asset='upper',tone='teal',x=24,y=310,w=492,h=260,start=0,end=144,enter='none',motion='push'),dict(kind='card',text='<b>example</b>',tone='paper',x=24,y=590,w=492,h=100,start=71,end=144,enter='rise',motion='none')]))
    def test_author_escapes_and_frame_timing(self):
        files=hf.author_project(self.scene());h="".join(files.values());self.assertIn('&lt;b&gt;example&lt;/b&gt;',h);self.assertNotIn('<b>example</b>',h);self.assertIn('data-start="2.366666"',h);self.assertIn('window.__timelines["scene-0"]=tl',h);self.assertIn('assets/upper.jpg',h);self.assertIn('compositions/captions.html',files);self.assertEqual(files['index.html'].count('data-track-kind="captions"'),1)
    def test_author_rejects_paths_and_unknown_fields(self):
        for field,value in [('asset','../../secret'),('kind','html'),('x',-1),('end',145),('enter','eval'),('javascript','alert(1)'),('start',True)]:
            with self.subTest(field=field):
                s=self.scene();s['hf_program']['layers'][0][field]=value
                with self.assertRaises(ValueError):hf.author_project(s)
    def test_distinct_programs_compile_different_html(self):
        s=self.scene();a=hf.author_project(s);s['hf_program']['layers'][0]['motion']='drift';self.assertNotEqual(a,hf.author_project(s))

if __name__=='__main__':unittest.main()
