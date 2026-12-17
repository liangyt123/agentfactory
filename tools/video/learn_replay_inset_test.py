"""Synthetic control tests for the lower-slot learner; not artistic acceptance."""
import copy
from pathlib import Path
import sqlite3
import tempfile
import unittest

import numpy as np

from learn_replay_inset import (
    RATE, HEIGHT, WIDTH, SCAN_H, align_cut, fit, partition, scan,
    save, fade_measured,
)


def plate(before=None, after=None, kind="hard"):
    """Make material-rich evidence on an unchanged opaque backdrop."""
    rng=np.random.default_rng(1501)
    size=(SCAN_H-HEIGHT//2,WIDTH,3)
    if before is None:
        before=rng.integers(5,185,size,dtype=np.uint8)
    if after is None:
        after=rng.integers(66,248,size,dtype=np.uint8)
    frames=np.full((7,HEIGHT,WIDTH,3),216,dtype=np.uint8)
    frames[...,2]=197
    view=frames[:,HEIGHT//2:SCAN_H]
    view[:3]=before
    view[3:]=after
    if kind=="fade":
        for i,t in enumerate((.23,.5,.75),start=2):
            view[i]=np.rint((1-t)*before+t*after).astype(np.uint8)
    return frames


def clips():
    frames=np.full((140*RATE,HEIGHT,WIDTH,3),100,dtype=np.uint8)
    for start in (10,16,43,49,78,84,123,129):
        j=start*RATE
        a=plate()
        frames[j-7:j+14]=np.concatenate((np.repeat(a[:1],7,axis=0),a,np.repeat(a[-1:],7,axis=0)))
    return frames


class InsetLearnTests(unittest.TestCase):
    def pair(self, data):
        f=np.full((38,HEIGHT,WIDTH,3),100,np.uint8)
        f[9:16]=data
        f[5:9]=data[0]
        f[16:21]=data[-1]
        sp, b=partition(len(f))
        return scan(f,sp,b)

    def test_global_change_is_not_inset(self):
        data=plate()
        data[3:,:HEIGHT//2]=34
        found, rejected=self.pair(data)
        self.assertEqual(found,[])
        self.assertTrue(rejected)

    def test_fade_discriminator_measures_mixed_endpoints(self):
        self.assertGreaterEqual(fade_measured(plate(kind="fade"),3,HEIGHT//2),1)
        self.assertEqual(fade_measured(plate(),3,HEIGHT//2),0)
        found, _=self.pair(plate(kind="fade"))
        self.assertEqual(found,[])

    def test_motion_registration_rejects_shifted_existing_photo(self):
        before=plate()[0,HEIGHT//2:SCAN_H]
        after=np.roll(before,4,axis=1)
        self.assertEqual(align_cut(before.astype(int),after.astype(int)),(0.,0.))
        found,_=self.pair(plate(before,after))
        self.assertEqual(found,[])

    def test_stable_caption_does_not_make_an_inset(self):
        data=plate(plate()[0,HEIGHT//2:SCAN_H],plate()[0,HEIGHT//2:SCAN_H])
        data[3:,SCAN_H+2:]=7
        found,_=self.pair(data)
        self.assertEqual(found,[])

    def test_add_on_blank_not_swap(self):
        blank=np.zeros((SCAN_H-HEIGHT//2,WIDTH,3),np.uint8)
        blank[:]=[216,216,197]
        found,rejected=self.pair(plate(before=blank))
        self.assertFalse(found)
        self.assertIn("blank_or_additive",{r["reason"] for r in rejected})

    def test_portable_fit_with_distinct_episodes_and_no_validation_influence(self):
        frames=clips()
        split,block=partition(len(frames))
        rows,rejected=scan(frames,split,block)
        before=fit(rows,rejected,"a"*64)
        altered=copy.deepcopy(rows)
        for row in altered:
            if row["fold"]!=0:
                row["box"]=[0,0,0,0]
                row["background"]="#111111"
        self.assertEqual(before,fit(altered,rejected,"a"*64))
        self.assertEqual(before["condition"]["min_assets"],2)
        self.assertEqual(before["action"]["box"],[0.,.5,1.,.3125])
        with tempfile.TemporaryDirectory() as tmp:
            p=Path(tmp)/"learned.sqlite"
            save(p,before)
            with sqlite3.connect(p) as con:
                self.assertEqual(con.execute("select id from learned_recipe").fetchone(),
                                 ("evidence_inset_swap",))
                self.assertNotIn("witness",con.execute("select payload from learned_recipe").fetchone()[0])

    def test_blind_blocks_and_no_one_episode_admission(self):
        split,block=partition(750*RATE)
        self.assertEqual(set(split[670*RATE:750*RATE]),{2})
        self.assertEqual(set(block[670*RATE:750*RATE]),{17,18})
        frames=clips()[:36*RATE]
        split,block=partition(len(frames))
        with self.assertRaisesRegex(ValueError,"insufficient recurrent"):
            fit(*scan(frames,split,block),"a"*64)


if __name__=="__main__":
    unittest.main()
