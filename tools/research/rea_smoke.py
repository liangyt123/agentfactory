"""Original FreeHand MCP client, original REA server, new media server.

No model service required. Public synthetic fixtures only.
"""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import zipfile
from research_entrypoint import register


def call(*args):
    return subprocess.check_output(['freehand','mcp',*args], text=True, timeout=90)


def main():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        home = root/'home'
        home.mkdir()
        os.environ['FREEHAND_HOME'] = str(home)
        os.environ['HOME'] = str(root)
        register()
        register()
        rea_tools = json.loads(call('tools','rea','--json'))
        media_tools = json.loads(call('tools','media','--json'))
        assert {'open_binary','inspect_artifact','inspect_analysis_view'} <= {x['name'] for x in rea_tools}
        assert 'inspect_video' in {x['name'] for x in media_tools}
        target = root/'fixture.zip'
        with zipfile.ZipFile(target,'w') as z:
            z.writestr('hello.txt','ordinary fixture')
        # Use the original CLI to prove a real evidence-producing operation.
        native = subprocess.check_output(['rea','inspect-artifact',str(target),'--json'],text=True,timeout=90)
        evidence = json.loads(native)
        assert 'evidence_id' in native and 'normalized_result' in native, native[:1000]
        # Direct MCP query on the original server via FreeHand. Retain the
        # provider session between open and inspect instead of emulating REA.
        call('call','rea','open_binary',json.dumps({'path':str(target)}))
        result = call('call','rea','inspect_artifact','{}')
        assert 'evidence_id' in result and 'normalized_result' in result, result[:1000]
        video = Path('/input/fixture.mp4')
        reply = json.loads(call('call','media','inspect_video',json.dumps(
            {'path':str(video),'start':3,'end':30,'step':5})))
        assert reply['schema']=='agentfactory.media-observation/v1'
        assert [x['frame'] for x in reply['samples']]==[3,8,13,18,23,28]
        assert reply['source_sha256']==hashlib.sha256(video.read_bytes()).hexdigest()
        assert reply['promotion_allowed'] is False
        # A valid registration must never silently replace an operator's entry.
        config = home/'config.json'
        value = json.loads(config.read_text())
        value['mcp_servers']['rea']['command']='/different/rea'
        config.write_text(json.dumps(value))
        before = config.read_bytes()
        try:
            register()
        except ValueError:
            assert config.read_bytes()==before
        else:
            raise AssertionError('conflicting entry accepted')
        print(json.dumps({'original_rea_cli':True,'original_rea_mcp':True,
                          'media_mcp':True,'rea_tools':len(rea_tools),
                          'sample_count':len(reply['samples']),'conflict_rejected':True}))


if __name__=='__main__':
    main()
