"""Evidence-scoped research on significant scene-change events, not shot recognition."""
import argparse, hashlib, json, math, statistics
from pathlib import Path

def sha(p): return hashlib.sha256(Path(p).read_bytes()).hexdigest()

def inspect(times, duration, threshold=0.5):
    if not (duration>0 and threshold>0 and all(0<=a<b<=duration for a,b in zip(times,times[1:]))): raise ValueError('invalid clock')
    if len(times)<2: raise ValueError('insufficient observations')
    gaps=[b-a for a,b in zip(times,times[1:])]
    groups=[[times[0]]]
    for t,g in zip(times[1:],gaps):
        if g<=threshold: groups[-1].append(t)
        else: groups.append([t])
    return {'events':len(times),'events_per_min':len(times)*60/duration,'groups':len(groups),'groups_per_min':len(groups)*60/duration,'multi_event_groups':sum(len(x)>1 for x in groups),'within_group_events':sum(len(x)-1 for x in groups),'median_event_gap_s':statistics.median(gaps),'median_group_start_gap_s':statistics.median([b[0]-a[0] for a,b in zip(groups,groups[1:])]) if len(groups)>1 else None,'groups_detail':[{'start_s':g[0],'end_s':g[-1],'events':len(g)} for g in groups]}

def compare(times,duration,threshold=.5):
    # Split on media clock, fit only the first 2/3. 0.5s declared based on current
    # renderer's <=0.3s transition window, not optimized against the reference.
    gaps=[(b,b-a<=threshold) for a,b in zip(times,times[1:])]
    train=[s for t,s in gaps if t<duration*2/3];test=[s for t,s in gaps if t>=duration*2/3]
    if len(train)<5 or len(test)<5: raise ValueError('insufficient split')
    iid=(sum(train)+1)/(len(train)+2)
    def p(v):
        rows=[b for a,b in zip(train,train[1:]) if a==v];return (sum(rows)+1)/(len(rows)+2)
    markov=[p(False),p(True)]
    def nll(probs):return -sum(math.log(pr if y else 1-pr) for y,pr in zip(test,probs))/len(test)
    a,b=nll([iid]*len(test)),nll([markov[int(x)] for x in [train[-1]]+test[:-1]])
    return {'split_s':duration*2/3,'training_gaps':len(train),'holdout_gaps':len(test),'train_iid_probability':iid,'train_conditional_probability':{'after_long':markov[0],'after_short':markov[1]},'holdout_mean_negative_log_likelihood':{'iid':a,'markov':b},'relative_loss_reduction':(a-b)/a,'selected':'markov' if b<a else 'iid','status':'within_source_exploratory','promotion_allowed':False}

def main():
    p=argparse.ArgumentParser();p.add_argument('reference',type=Path);p.add_argument('output',type=Path);p.add_argument('--baseline-scan',type=Path);p.add_argument('--baseline-duration',type=float);p.add_argument('--candidate-scan',type=Path);p.add_argument('--candidate-duration',type=float);a=p.parse_args()
    import re
    obj=json.loads(a.reference.read_text());t=[x['time_ms']/1000 for x in obj['cuts']];d=obj['duration_ms']/1000
    out={'schema':'agentfactory.rea.rhythm-research/v1','reference_scan_sha256':sha(a.reference),'reference_video_sha256':obj['source_sha256'],'threshold_seconds':.5,'reference':inspect(t,d),'mechanism_comparison':compare(t,d),'limitations':['Scene-change events are not actual shot labels; a group may represent multiple cuts or an effect.','Same-reference chronological holdout is not independent media; no raw reference re-decode in this run.','Conditional predictability is not proof of the original editor mechanism or semantic relevance.','No automatic promotion.']}
    for key,scan,duration in [('baseline',a.baseline_scan,a.baseline_duration),('candidate',a.candidate_scan,a.candidate_duration)]:
        if scan:out[key]={'scan_sha256':sha(scan),**inspect([float(x) for x in re.findall(r'pts_time:([\d.]+)',scan.read_text())],duration)}
    with a.output.open('x') as f:json.dump(out,f,ensure_ascii=False,indent=2,allow_nan=False)
if __name__=='__main__':main()
