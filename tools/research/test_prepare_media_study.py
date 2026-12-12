import json
from pathlib import Path
import tempfile
import unittest
from prepare_media_study import prepare


class PrepareTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.base = Path(self.tmp.name)
        self.source = self.base/'source.mp4'
        self.source.write_bytes(b'fixture')
        self.root = self.base/'study'
        self.image = 'sha256:'+'a'*64

    def run_prepare(self, **kw):
        args = dict(source=self.source,root=self.root,image=self.image,start=149,end=171,step=2)
        args.update(kw)
        return prepare(**args)

    def test_contract(self):
        r = json.loads(self.run_prepare().read_text())
        self.assertEqual(r['media_verification'], dict(source='reference.mp4',start=149,end=171,step=2))
        self.assertFalse(r['allow_network'])
        self.assertEqual((Path(r['input'])/'reference.mp4').read_bytes(), self.source.read_bytes())
        self.assertFalse(Path(r['output']).exists())
        self.assertIn('/work/media-evidence.json', Path(r['task']).read_text())
        with self.assertRaises(FileExistsError):
            self.run_prepare()
        self.assertTrue(Path(r['task']).exists())

    def test_invalid(self):
        for args in (dict(image='latest'),dict(step=0),dict(end=500),dict(timeout=1)):
            with self.assertRaises(ValueError):
                self.run_prepare(**args)
            self.assertFalse(self.root.exists())

    def test_explicit_network(self):
        self.assertTrue(json.loads(self.run_prepare(allow_network=True).read_text())['allow_network'])

    def test_symlink(self):
        link=self.base/'link.mp4'
        link.symlink_to(self.source)
        with self.assertRaises(ValueError):
            self.run_prepare(source=link)


if __name__ == '__main__':
    unittest.main()
