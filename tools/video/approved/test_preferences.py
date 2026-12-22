import unittest, sqlite3
import numpy as np
from preferences import resolve, SCHEMA
from render import contrast_cuts, score


class PreferencesTest(unittest.TestCase):
    def test_isolation(self):
        db = sqlite3.connect(":memory:")
        db.execute(SCHEMA)
        db.execute("INSERT INTO video_preferences VALUES ('a','red','pulse',280,1)")
        db.execute("INSERT INTO video_preferences(user_id) VALUES ('b')")
        self.assertEqual(resolve(db, "a")["theme"], "red")
        self.assertEqual(
            resolve(db, "b"),
            dict(theme="original", music="off", contrast_pause_ms=0, revision=1),
        )
        with self.assertRaises(ValueError):
            resolve(db, "' OR 1=1 --")
        with self.assertRaises(sqlite3.IntegrityError):
            db.execute("UPDATE video_preferences SET contrast_pause_ms=10")
        db.close()

    def test_pause_requires_silence_and_contrast(self):
        frames = [([], 0)] * 100
        audio = np.full(100 * 1600, 0.05)
        audio[25 * 1600 : 55 * 1600] = 0
        self.assertEqual(contrast_cuts(frames, audio, 280), [])
        frames[42] = ([["strip", [4, 0.2, "left"], {}]], 4)
        frames[60] = ([["strip", [4, 0, "right", 550, 42, True], {}]], 4)
        self.assertEqual(contrast_cuts(frames, audio, 280), [(29, 51)])
        self.assertEqual(contrast_cuts(frames, audio, 0), [])
        audio[40 * 1600] = 0.03
        self.assertEqual(contrast_cuts(frames, audio, 280), [])

    def test_music(self):
        music = score(120)
        self.assertEqual(len(music), 120 * 1600)
        self.assertGreater(music.std(), 0.01)
        np.testing.assert_array_equal(music, score(120))


if __name__ == "__main__":
    unittest.main()
