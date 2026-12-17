"""Unit-only tests of the offline scorecard; no historical files or renderer."""
from pathlib import Path
import tempfile
import unittest

from review_case_eval import LABELS, bytes_pinned, historical_seam, score, summarize, verdict


class ReviewCaseEvalTests(unittest.TestCase):
    def test_exact_mismatch_miss_false_block_wrong_cause_and_abstain_are_separate(self):
        positive,negative=LABELS[1],LABELS[0]
        outcomes=[
            score(positive,verdict("allow",positive.cause)),
            score(negative,verdict("block",negative.cause)),
            score(positive,verdict("block","unrelated")),
            score(negative,verdict("allow","not_found")),
            score(negative,verdict("block","other_cause")),
            score(positive,verdict("abstain","missing_data")),
        ]
        self.assertEqual(summarize(outcomes),dict(cases=6,exact_match=2,false_block=1,
                                                missed_defect=1,wrong_cause=1,abstained=1))

    def test_only_scoped_seam_witnesses_and_verified_endpoint_can_support_a_classification(self):
        ab=dict(schema="agentfactory.containment-seam-ab/v1",isolation_asserted=True,
                transition_target_frames=[12,17],same_stable_card_from_frame=17,
                compared_decoded_frame_mae=[
                    dict(frame=8,old_vs_host=2,new_vs_host=19),
                    dict(frame=10,old_vs_host=1,new_vs_host=20),
                    dict(frame=17,new_vs_previous_render=2),
                ])
        full=dict(schema="agentfactory.full-containment-seam-proof/v1",input_hashes_unchanged=True,
                  reference_not_available=True,unchanged_stable_document_start_frame=17,
                  transition=dict(first=12,stop=17,policy="retain_backing_until_first_verified_card"))
        self.assertEqual(historical_seam(ab,full,"old")["cause"],"intermediate_full_host_flash")
        self.assertEqual(historical_seam(ab,full,"new")["cause"],"intentional_verified_card_entry")
        ab["compared_decoded_frame_mae"][0]["new_vs_host"]=9
        self.assertEqual(historical_seam(ab,full,"new")["cause"],"ambiguous_gap_evidence")
        ab["compared_decoded_frame_mae"][-1]["new_vs_previous_render"]=9
        self.assertEqual(historical_seam(ab,full,"new")["cause"],"unmatched_card_endpoint")

    def test_mutated_artifacts_are_not_labeled_historical(self):
        with tempfile.TemporaryDirectory() as d:
            path=Path(d)/"restored.json"
            path.write_bytes(b"{}")
            with self.assertRaisesRegex(ValueError,"unexpected offline asset digest"):
                bytes_pinned(path,"seam_ab")


if __name__=="__main__":
    unittest.main()
