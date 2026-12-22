import sqlite3,sys,hashlib
from pathlib import Path
db=sqlite3.connect(sys.argv[1])
for name,sha,data in db.execute('select * from sources'):
    assert hashlib.sha256(data).hexdigest()==sha and data==(Path(sys.argv[2])/name).read_bytes()
print('# 兔子念经母版提取初审稿\n')
print('本表来自已保存的 YAML。帧号从 0 开始，30 fps。帧号是取证点，不能据此把首末帧之间整段当成转场。候选尚未批准。\n')
def table(head,rows):
    print('| '+' | '.join(head)+' |')
    print('|'+'---|'*len(head))
    for row in rows:
        print('| '+' | '.join(str(v).replace('|','\\|').replace('\n',' ') for v in row)+' |')
    print()
table(['维度','观察','对应组','未确认范围'],db.execute('select * from visual'))
for key,action,clause,scene,layers,boundary,counter,review in db.execute('select id,action,clause,scene,layers,boundary,counterexample,review from rules order by id'):
    print('##',key,action,'\n')
    frames=', '.join(str(r[0]) for r in db.execute('select frame from evidence where rule_id=? order by frame',(key,)))
    table(['检查项','提取结果'],zip(['句式','场面序列','图层与遮挡','边界','反例','验收','证据帧'],[clause,scene,layers,boundary,counter,review,frames]))
