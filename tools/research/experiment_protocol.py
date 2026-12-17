"""Domain-independent, evidence-bound experiment ledger. Not a scheduler.

A caller (human or external agent) may introduce new trusted experiment tools.
Reports are measurements, not authenticated proof; a trusted runner owns them.
Never execute commands taken from a model response. No automatic publication.
"""
import hashlib
import json
import math
from pathlib import Path


def sha(path):
    with Path(path).open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def digest(obj):
    return hashlib.sha256(json.dumps(obj, sort_keys=True, separators=(',', ':'),
                                     allow_nan=False).encode()).hexdigest()


def require(condition, message):
    if not condition:
        raise ValueError(message)


def is_hash(x):
    return isinstance(x, str) and len(x) == 64 and all(c in '0123456789abcdef' for c in x)


def write_new(path, obj):
    with Path(path).open('x', encoding='utf-8') as f:
        json.dump(obj, f, ensure_ascii=False, indent=2, allow_nan=False)
        f.write('\n')


def compare(observations, train, holdout, candidates, baseline, tolerance, min_gain, budget=8):
    """Choose using training only, then evaluate chosen model against frozen holdout.

    Candidates contain prediction vectors, not code or tool commands. All samples
    must be covered. Each candidate must be developed without holdout feedback.
    If a holdout fails, a new independently collected test set is required.
    """
    require(0 < len(observations) <= 10000 and train and holdout and
            all(type(i) is int for i in train + holdout) and
            len(set(train + holdout)) == len(train) + len(holdout) and
            set(train + holdout) == set(range(len(observations))), 'invalid split')
    require(type(budget) is int and 2 <= budget <= 32 and 2 <= len(candidates) <= budget and
            baseline in candidates and math.isfinite(tolerance) and tolerance > 0 and
            math.isfinite(min_gain) and 0 <= min_gain < 1, 'invalid experiment policy')
    dims = len(observations[0])
    def valid(rows):
        return len(rows) == len(observations) and all(len(r) == dims and
            all(type(x) in (int, float) and math.isfinite(x) for x in r) for r in rows)
    require(dims > 0 and valid(observations) and all(valid(c) for c in candidates.values()), 'incomplete/nonfinite measurements')
    def rmse(rows, ids):
        return math.sqrt(sum(sum((rows[i][j]-observations[i][j])**2 for j in range(dims)) for i in ids)/len(ids))
    scores = {k: rmse(v, train) for k,v in candidates.items()}
    best = min(scores, key=lambda k:(scores[k],k))
    old, new = rmse(candidates[baseline],holdout), rmse(candidates[best],holdout)
    gain = (old-new)/old if old else 0.0
    passed = new <= tolerance and gain >= min_gain and best != baseline
    return dict(train_rmse=scores, selected=best, baseline=baseline,
                holdout_baseline_rmse=old, holdout_selected_rmse=new, holdout_gain=gain,
                status='measurement_passed' if passed else 'research_required',
                next_action='transfer_test' if passed else 'collect_new_evidence_and_research',
                promotion_allowed=False)


def transfer_gate(comparison, reference_hash, tool_hash, cases, tolerance, min_cases=2):
    """Require actual output evidence on different inputs, not fit alone."""
    require(is_hash(reference_hash) and is_hash(tool_hash) and type(min_cases) is int and
            2 <= min_cases <= 16 and math.isfinite(tolerance) and tolerance > 0, 'invalid transfer policy')
    inputs, outputs = set(), set()
    for c in cases:
        i, o = c['input_sha256'], c['output_sha256']
        require(is_hash(i) and is_hash(o) and i not in inputs and o not in outputs and
                i != reference_hash and c['tool_sha256'] == tool_hash and
                type(c['frames']) is int and c['frames'] > 0 and
                type(c['decoded_frames']) is int and 0 <= c['decoded_frames'] <= c['frames'] and
                type(c['max_error']) in (float,int) and math.isfinite(c['max_error']) and c['max_error'] >= 0,
                'invalid transfer evidence')
        inputs.add(i); outputs.add(o)
    passed = (comparison['status'] == 'measurement_passed' and len(cases) >= min_cases and
              all(c['frames'] == c['decoded_frames'] and c['max_error'] <= tolerance for c in cases))
    return dict(status='experimental_skill_candidate' if passed else 'research_required',
                promotion_allowed=False, next_action='independent_regression_review' if passed else 'investigate_transfer_failure',
                reference_sha256=reference_hash, tool_sha256=tool_hash, cases=cases,
                limitations=['Measurement evidence is not authenticated by the ledger.',
                             'Candidate status is not production promotion or artistic equivalence.'])


def compose(spans, frames):
    """A minimal deterministic sequential skill composition contract.
    No overlapping clips, gaps, or implicit tool execution. A domain renderer
    owns transition semantics and must remeasure composed output.
    """
    require(type(frames) is int and 0 < frames <= 54000 and 0 < len(spans) <= 256, 'invalid timeline')
    end = 0
    for s in spans:
        require(set(s) == {'start','end','skill_sha256'} and type(s['start']) is int and type(s['end']) is int and
                s['start'] == end and end < s['end'] <= frames and is_hash(s['skill_sha256']), 'invalid composition span')
        end = s['end']
    require(end == frames, 'incomplete composition')
    return digest(spans)
