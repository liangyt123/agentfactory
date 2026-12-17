"""Independent unit contracts for real-reference migration, without private media."""
import sys, tempfile, unittest
from pathlib import Path
import numpy as np
from PIL import Image
sys.path.insert(0,str(Path(__file__).resolve().parents[1]/'video'))
import template_migration as m

class TemplateMigrationTests(unittest.TestCase):
    def setUp(self):
        self.cues=[{'start_ms':1000,'end_ms':3000,'text':'测试数据123%'},{'start_ms':3000,'end_ms':5000,'text':'下一步生产'}]
        self.asset={'editorial_card':True,'card_role':'data','rows':[[1,'123%'],[2,'生产']]}
        self.plan={'assets':{'card':self.asset}}
        self.shot={'mode':'card','start':30,'end':150,'card_timing':'progressive/v1','editorial_role':'data'}
    def test_card_source_and_clock(self):
        self.assertEqual(m.card_contract(self.plan,self.shot,self.cues),[30,90])
        self.asset['rows'][1][1]='未提供的数据'
        with self.assertRaises(ValueError):m.card_contract(self.plan,self.shot,self.cues)
    def test_reject_wrong_clock(self):
        self.shot['end']=80
        with self.assertRaises(ValueError):m.card_contract(self.plan,self.shot,self.cues)
    def test_progressive_visibility(self):
        image=np.full((960,540,3),245,dtype=np.uint8)
        early=m.progressive_card(image,[30,90],50)
        late=m.progressive_card(image,[30,90],100)
        self.assertTrue(np.all(early[m.card_region(2,1)]==m.CARD_BG))
        self.assertTrue(np.all(late[m.card_region(2,1)]==245))
        self.assertTrue(np.all(image==245))
    def test_brand_bound(self):
        self.plan['editorial_brand']={'name':[1,'测试'],'tagline':[2,'生产']}
        self.assertEqual(m.brand_contract(self.plan,self.cues),['测试','生产'])
        self.plan['editorial_brand']['name']=[1,'虚构品牌']
        with self.assertRaises(ValueError):m.brand_contract(self.plan,self.cues)
    def test_noncard_program_rejected(self):
        with self.assertRaises(ValueError):m.card_contract(self.plan,dict(self.shot,mode='person'),self.cues)


class VisualProfileTests(unittest.TestCase):
    def test_ratio_not_relative_growth(self):
        self.assertEqual(m.bounded_ratio('产能利用率逼近94%'),94)
        self.assertEqual(m.bounded_ratio('毛利率要稳在80%'),80)
        self.assertIsNone(m.bounded_ratio('环比提升了17.5%'))
        self.assertIsNone(m.bounded_ratio('产能利用率120%'))
    def test_gauge_progress(self):
        x0,x1,y=m.gauge_geometry(2,1)
        for progress in (0,.33,.67,1):
            im=np.zeros((960,540,3),dtype=np.uint8)
            m.draw_gauge(im,2,1,80,progress)
            frac=np.all(im[y+5,x0:x1]==m.GAUGE_COLOR,axis=1).mean()
            self.assertAlmostEqual(frac,.8*progress,delta=.005)
    def test_presenter_inset_local(self):
        im=np.zeros((960,540,3),dtype=np.uint8)
        src=np.full_like(im,170)
        out=m.presenter_tile(im,src)
        x,y=m.PIP_CENTER
        self.assertTrue(np.all(out[y,x]==170))
        self.assertTrue(np.all(out[10,10]==0))
    def test_missing_source_frame_rejected(self):
        im=np.zeros((960,540,3),dtype=np.uint8)
        with self.assertRaises(ValueError):
            m.progressive_card(im,[30],50,{'visual_profile':'data-live/v1','rows':[[1,'测试']]})
    def test_profile_role_mismatch(self):
        cues=[{'start_ms':1000,'end_ms':3000,'text':'测试'}]
        plan={'assets':{'card':{'editorial_card':True,'card_role':'flow','rows':[[1,'测试']],'visual_profile':'data-live/v1'}}}
        shot={'mode':'card','start':30,'end':90,'card_timing':'progressive/v1','editorial_role':'flow'}
        with self.assertRaises(ValueError):m.card_contract(plan,shot,cues)

class DynamicFlowTests(unittest.TestCase):
    def test_cue_linked_flow(self):
        n=3;starts=[0,30,60];a,b=m.flow_center(n,0),m.flow_center(n,1)
        positions=[]
        for i in (26,35,41,50):
            im=np.zeros((960,540,3),dtype=np.uint8);m.flow_pulse(im,starts,i)
            mask=np.linalg.norm(im[a-4:b+8,m.FLOW_X-7:m.FLOW_X+8].astype(float)-np.array(m.FLOW_COLOR),axis=2)<50
            ys=np.where(mask)[0]
            if i<30:self.assertEqual(len(ys),0)
            else:positions.append(float(ys.max()))
        self.assertTrue(positions[0]<positions[1]<positions[2])
    def test_independent_object_entry(self):
        from PIL import ImageDraw
        n=3;starts=[0,90,180];im=Image.new('RGB',(540,960),'#153744');d=ImageDraw.Draw(im)
        for i,kind in enumerate(('server','storage','chip')):m.draw_3d_icon(d,kind,135,m.flow_center(n,i))
        orig=np.asarray(im)[:,:,::-1].copy();region=m.object_region(n,1);baseline=m.object_center(orig,region)
        self.assertIsNotNone(baseline)
        for elapsed in (-4,5,11,21):
            out=m.progressive_card(orig,starts,90+elapsed,{'visual_profile':'flow-object/v1'})
            observed=m.object_center(out,region)
            if elapsed<0:self.assertIsNone(observed)
            else:self.assertAlmostEqual(observed,baseline+m.object_shift(elapsed),delta=3)
        self.assertTrue(np.all(orig==np.asarray(im)[:,:,::-1]))
    def test_ambiguous_percent_not_a_ratio(self):
        self.assertIsNone(m.bounded_ratio('涨幅20%，毛利率80%'))
        self.assertIsNone(m.bounded_ratio('毛利率下降了5%至80%'))
    def test_cinematic_requires_separated_cues(self):
        cues=[{'start_ms':1000,'end_ms':1300,'text':'算力'},{'start_ms':1300,'end_ms':3000,'text':'存储'}]
        plan={'assets':{'card':{'editorial_card':True,'card_role':'flow','card_style':'cinematic','visual_profile':'flow-object/v1','rows':[[1,'算力'],[2,'存储']]}}}
        shot={'mode':'card','start':30,'end':90,'card_timing':'progressive/v1','editorial_role':'flow'}
        with self.assertRaises(ValueError):m.card_contract(plan,shot,cues)

class PerspectiveWorldTests(unittest.TestCase):
    def test_camera_perspective_and_stage_visibility(self):
        import world_scene as w
        im=np.zeros((960,540,3),np.uint8);starts=[0,90,180]
        for kinds in (['server','storage','chip'],['factory','orders','equipment']):
            asset={'world_kinds':kinds,'world_end':300}
            for f in (25,86,115,176,205,288):
                rendered=w.scene(im,starts,f,asset)
                self.assertTrue(np.array_equal(rendered[:w.Y0],im[:w.Y0]))
                self.assertTrue(np.array_equal(rendered[w.Y1:],im[w.Y1:]))
                for j,x in enumerate(w.measure(rendered)):
                    if f<starts[j]:self.assertLessEqual(x['pixels'],90)
                    else:
                        self.assertGreaterEqual(x['pixels'],140)
                        self.assertAlmostEqual(x['center_x'],w.expected_x(j,f,starts,300),delta=42)
            self.assertGreater(abs(w.expected_x(0,25,starts,300)-w.expected_x(0,288,starts,300)),15)
    def test_scene_rejects_unsupported_geometry(self):
        cues=[{'start_ms':1000,'end_ms':3000,'text':'AI推理'},{'start_ms':3000,'end_ms':5000,'text':'储存'},{'start_ms':5000,'end_ms':7000,'text':'高端闪存'}]
        asset={'editorial_card':True,'card_role':'flow','card_style':'cinematic','visual_profile':'flow-world/v1','rows':[[1,'AI推理'],[2,'储存'],[3,'高端闪存']],'world_kinds':['server','storage','chip'],'world_end':210}
        plan={'assets':{'card':asset}};shot={'mode':'card','start':30,'end':210,'card_timing':'progressive/v1','editorial_role':'flow'}
        self.assertEqual(m.card_contract(plan,shot,cues),[30,90,150]);asset['world_kinds'][0]='factory'
        with self.assertRaises(ValueError):m.card_contract(plan,shot,cues)
    def test_new_world_mechanisms_are_local_and_bounded(self):
        import world_scene as w
        image=np.zeros((960,540,3),np.uint8);starts=[0,90,180]
        a={'world_kinds':['server','storage','chip'],'world_end':300}
        baseline=w.scene(image,starts,240,a)
        for d,q in ((1,1000),(0,1800),(1,1400)):
            variant=w.scene(image,starts,240,dict(a,world_detail=d,world_packet_milli=q))
            self.assertTrue(np.array_equal(variant[:w.Y0],baseline[:w.Y0]))
            self.assertTrue(np.array_equal(variant[w.Y1:],baseline[w.Y1:]))
            self.assertGreater(np.count_nonzero(variant!=baseline),100)
            self.assertTrue(all(x['pixels']>=140 for x in w.measure(variant)))
        for d,q in ((2,1000),(True,1000),(0,999),(0,1801)):
            with self.assertRaises(ValueError):w.scene(image,starts,240,dict(a,world_detail=d,world_packet_milli=q))

    def test_legacy_flat_card_is_negative_control(self):
        import world_scene as w
        # No concept surfaces, so cannot pass the world presence check.
        flat=np.full((960,540,3),m.CARD_BG,dtype=np.uint8)
        self.assertTrue(all(x['pixels']<140 for x in w.measure(flat)))
        # The independent UI progress line is deliberately outside scene evidence.
        flat[685:691,43:497]=[188,209,95]
        self.assertTrue(all(x['pixels']<140 for x in w.measure(flat)))

if __name__=='__main__':unittest.main()
