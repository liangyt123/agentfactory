"""Research only. Run with Python 3.10+, PyYAML and sqlite-vec==0.1.9."""
import hashlib, json, math, re, sqlite3, sys
from pathlib import Path
import sqlite_vec
import yaml

# Editorial retrieval cues, never observations or approvals.
CUES = """开场 标题 传言
解释 圆形讲者 证据先出现
评论 恐慌 警示
因果 条件 后果 焦点
纠正 推近 换字
人物引言 名人名言 引用 撕纸 逐行
对比 多项数据 同时展示
报道 数据卡 直切
数据卡 快进慢出
误解 澄清 小窗跨页 换图表
历史趋势 放大图表 峰值
强调关键词 暗角
作者 文章 标题先行
观点归属 纸张替换
引述 比喻 圆窗跨切
占比 分屏 上下分区
事件复盘 矩形讲者
历史回顾 档案 画面做旧
总分 列举 国家 逐项追加
固定边框 内部换片
多份证据 分步叠加
拖影 闪屏 负片
结尾 收束 回到真人 淡入淡出
单帧残留 拖尾
资金流向 局部运动
反问 纯口播 不加图卡""".splitlines()
GROUPS = ['结尾 结束 收尾 收束 最后', '淡入淡出 叠化 渐隐 渐显',
          '名人名言 人物引言 引用 引述 原话 引文', '逐项追加 逐个出现 依次列出 列举',
          '纯口播 不加图卡 不加素材 只说话', '小窗跨页 保留小窗 小窗不动 小窗不变',
          '分屏 分区', '快进慢出 进快出慢', '历史回顾 档案 回忆往事']

def vector(s):
    v = [0.] * 2048
    for word in re.findall(r'[一-鿿a-z0-9]+', s.lower()):
        for i in range(len(word)-1):
            k = int.from_bytes(hashlib.sha256(word[i:i+2].encode()).digest()[:4],'little')
            v[k % 2000] += 1
    for i,group in enumerate(GROUPS):
        if any(term in s for term in group.split()):
            v[2000+i] = 5
    norm = math.hypot(*v)
    if not norm:
        raise ValueError('请至少输入两个相邻的汉字或字母')
    return sqlite_vec.serialize_float32([x/norm for x in v])

def connect(path):
    db = sqlite3.connect(path)
    db.enable_load_extension(True)
    sqlite_vec.load(db)
    db.enable_load_extension(False)
    return db

def search(db, query):
    return db.execute("""SELECT id,action,clause,boundary,counterexample,round(distance,3)
        FROM vectors JOIN rules ON rules.rowid=vectors.rowid
        WHERE embedding MATCH ? AND k=5 ORDER BY distance""",(vector(query),)).fetchall()

def build(root, dest):
    if dest.exists():
        raise FileExistsError(dest)
    source = next(root.glob('兔子念经-母版提取验收草稿.yaml'))
    data = yaml.safe_load(source.read_bytes())
    meta = data['本片实例']
    rules = data['本片26组源绑定候选规则']
    assert meta['owner_gate']['production_eligible'] is False
    db = connect(dest)
    db.executescript("""
    CREATE TABLE sources(name TEXT PRIMARY KEY, sha256 TEXT, original BLOB);
    CREATE TABLE rules(rowid INTEGER PRIMARY KEY,id TEXT UNIQUE,action TEXT,clause TEXT,scene TEXT,layers TEXT,
        boundary TEXT,counterexample TEXT,review TEXT,cues TEXT,detail TEXT,
        production_eligible INTEGER DEFAULT 0 CHECK(production_eligible=0) NOT NULL);
    CREATE TABLE evidence(rule_id TEXT,frame INTEGER,seconds REAL,ref TEXT,PRIMARY KEY(rule_id,frame));
    CREATE INDEX by_frame ON evidence(frame);
    CREATE TABLE edges(rule_id TEXT,relation TEXT,target TEXT,PRIMARY KEY(rule_id,relation,target));
    CREATE TABLE strategies(name TEXT PRIMARY KEY,detail TEXT);
    CREATE TABLE visual(name TEXT PRIMARY KEY,observation TEXT,refs TEXT,limits TEXT);
    CREATE VIRTUAL TABLE vectors USING vec0(embedding float[2048] distance_metric=cosine);
    """)
    dump = lambda x: json.dumps(x,ensure_ascii=False)
    for name in (source.name,'参考视频通用提取契约-草案.yaml','母版叠层复核-私有断点.yaml'):
        raw = (root/name).read_bytes()
        db.execute('INSERT INTO sources VALUES(?,?,?)',(name,hashlib.sha256(raw).hexdigest(),raw))
    db.executemany('INSERT INTO strategies VALUES(?,?)',[(k,dump(v)) for k,v in meta['旧研究策略19项'].items()])
    db.executemany('INSERT INTO visual VALUES(?,?,?,?)',data['视觉维度提取_未批准'])
    for n,(r,cue) in enumerate(zip(rules,CUES,strict=True),1):
        key = r['id']
        assert key == f'R{n:02}' and r['可执行建议_非当前已实现']['owner_approved'] is False
        fields = [r[k] for k in '动作 句式 场面序列 图层与遮挡 边界 反例 验收'.split()]
        db.execute('INSERT INTO rules VALUES(NULL,?,?,?,?,?,?,?,?,?,?,0)',(key,*fields,cue,dump(r)))
        db.execute('INSERT INTO vectors(rowid,embedding) VALUES(?,?)',(n,vector(' '.join([cue,cue,*fields[:2]]))))
        for e in r['已绑定精确帧证据']:
            assert 0<=e['frame']<25439 and abs(e['frame']/30-e['t_s'])<.0001
            db.execute('INSERT INTO evidence VALUES(?,?,?,?)',(key,e['frame'],e['t_s'],e['ref']))
        for rel,targets in [('track',r['可执行建议_非当前已实现']['independent_tracks']),('cue',cue.split())]:
            db.executemany('INSERT INTO edges VALUES(?,?,?)',[(key,rel,t) for t in targets])
    db.commit()
    print(db.execute('SELECT count(*),count(distinct frame) FROM evidence').fetchone())
    for q in ['收尾渐隐回到真人','名人名言逐行显示','小窗不动换图表','纯口播反问','依次列出国家','进快出慢']:
        print(q,[x[0] for x in search(db,q)])
    db.close()

if __name__ == '__main__':
    if sys.argv[1]=='build':
        build(Path(sys.argv[2]),Path(sys.argv[3]))
    elif sys.argv[1]=='search':
        for row in search(connect(sys.argv[2]),sys.argv[3]):
            print(*row,sep='\n')
