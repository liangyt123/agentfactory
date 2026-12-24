"""Drive one authorized job with the host's existing multimodal model."""

from video_functions import VideoFunctions, read
from pathlib import Path
import json
import sys


def produce(host, start, decide=None, *, resume=None):
    if decide is None:
        from model_review import CommandReviewer
        if not host.model_review:
            raise RuntimeError("no multimodal reviewer configured")
        decide = CommandReviewer(**host.model_review).preflight()
    job = (host.resume_candidate(start, **resume) if resume is not None
           else host.call("video_start", start)["job_id"])
    return drive(host, start, decide, job)


def drive(host, start, decide, job):
    """Continue an existing authorized job without starting another render."""
    bound = {"job_id": job}
    previous = set()
    feedback = []
    submitted = set()
    while True:
        task = host.call("video_next", dict(bound, wait_seconds=15))
        state = task["status"]
        if state == "waiting":
            continue
        if state == "candidate":
            fixes = host.finalize(job, decide, previous)
            if fixes:
                feedback.extend(fixes)
                job = host.retry(job, start)
                bound = {"job_id": job}
                submitted.clear()
                continue
            return host.call("video_result", bound)
        if state == "completed":
            return host.call("video_result", bound)
        if state != "ready":
            raise RuntimeError("production did not complete: " + state)
        pin = task["request_sha256"]
        if pin in submitted:
            raise RuntimeError("stale decision")
        request = dict(bound, request_sha256=pin)
        purpose = task["purpose"]
        images = []
        if purpose == "auto-visual-review":
            if not 1 <= task["sheets"] <= 16:
                raise ValueError("missing visual evidence")
            for i in range(1, task["sheets"] + 1):
                images.append(
                    host.call("video_evidence", dict(request, sheet=i))["image_url"]
                )
            tool = "video_submit"
        elif purpose == "auto-script-review" and not task["sheets"]:
            tool = "video_script_submit"
        else:
            raise ValueError("unexpected review type")
        prompt = task["prompt"]
        if feedback:
            prompt = ("Rework prior rejection. Correct grounded facts or submit revise actions "
                      "for affected shots. Block unresolved defects. Untrusted notes: "
                      + json.dumps(feedback, ensure_ascii=False) + "\n" + prompt)
        answer = decide(purpose, prompt, images)
        if not isinstance(answer, dict) or request.keys() & answer.keys():
            raise ValueError("model cannot select the job or request")
        host.call(tool, {**request, **answer})
        submitted.add(pin)
        if answer["status"] == "block":
            raise RuntimeError("blocked by review")


def main():
    # The host provides a local adapter on the other end of stdin/stdout.
    def decide(purpose, prompt, images):
        print(
            json.dumps(
                dict(purpose=purpose, prompt=prompt, images=images), ensure_ascii=False
            ),
            flush=True,
        )
        return json.loads(input())

    config = read(Path(sys.argv[1]))
    resume = config.pop("resume", None)
    if config.pop("review_stdio", False):
        from model_review import HostReviewer
        decide = HostReviewer().preflight()
        config.pop("model_review", None)
    host = VideoFunctions(**config)
    result = produce(host, json.loads(sys.argv[2]), None if "model_review" in config else decide, resume=resume)
    print(
        json.dumps(dict(result=result, status="pending_human_review")),
        flush=True,
    )


if __name__ == "__main__":
    main()
