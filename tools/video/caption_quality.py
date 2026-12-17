"""Separate the subtitle release gate from source or numeric grounding."""
import re

DUAL_ASR = "agentfactory.dual-asr-observed-narration/v1"


def preview_allowed(voice, explicitly_allowed):
    if voice.get("schema") == DUAL_ASR and not explicitly_allowed:
        raise ValueError("caption quality not verified: raw-ASR playback requires --allow-unverified-caption-preview")


def contextual_terms(cues):
    """Narrow, conservative display fix, preserving every other word.

    A complete term introduced earlier and corroborated by both audio reads
    can be reused in an obvious mention of the same topic. This does not
    promote any caption to verified, even when the two decoders agree.
    """
    from cue_phonetics import keys_match, verified_caption_term
    crisis_established = False
    for cue in cues:
        readings = cue.get("asr_readings")
        if not isinstance(readings, list) or len(readings) != 2:
            continue
        text = cue.get("display_text",cue["text"])
        established_here=("金融危机" in text and keys_match("金融危机",readings))
        if established_here:
            crisis_established=True
            continue
        if not crisis_established:
            continue
        # Match only an immediately contextualized reference, not every
        # homophone throughout the talk.
        if not re.search(r"(?:证明|说明|判断).{0,12}(?:要来了|即将到来|将发生)",text):
            continue
        corrected=verified_caption_term(text,"危机",readings)
        if corrected!=text:
            cue["display_text"]=corrected
            cue["caption_status"]="context_term_repaired_otherwise_unverified"


def assessment(voice, cues):
    if voice.get("schema") != DUAL_ASR:
        return dict(status="not_evaluated_by_raw_asr_gate",publishable=False)
    counts={"dual_asr_disagreement":0, "context_term_repairs":0}
    for cue in cues:
        readings=cue["asr_readings"]
        simplified=lambda x:"".join(c for c in x if c.isalnum())
        counts["dual_asr_disagreement"]+=simplified(readings[0])!=simplified(readings[1])
        counts["context_term_repairs"]+=cue.get("caption_status")=="context_term_repaired_otherwise_unverified"
    return dict(status="unverified_requires_subtitle_review",publishable=False,**counts)
