package main

import (
	"os/exec"
	"strings"
	"testing"
)

func runtimeSuiteFixture() runtimeSuite {
	return runtimeSuite{Cases: []runtimeCase{{ID: "movement", Steps: []runtimeStep{
		{Action: "hold", Key: "ArrowRight", DurationMS: 250},
		{Action: "expect_text", Target: "position", Equals: "moved"},
	}}}}
}

func TestRuntimeSuiteRequiresActualInputAndVisibleAssertion(t *testing.T) {
	suite := runtimeSuiteFixture()
	if err := validateRuntimeSuite(suite); err != nil {
		t.Fatal(err)
	}
	suite.Cases[0].Steps[0].Action = "evaluate"
	if validateRuntimeSuite(suite) == nil {
		t.Fatal("arbitrary script action accepted")
	}
	suite = runtimeSuiteFixture()
	suite.Cases[0].Steps = []runtimeStep{{Action: "expect_text", Target: "position", Equals: "moved"}, {Action: "press", Key: "ArrowRight"}}
	if validateRuntimeSuite(suite) == nil {
		t.Fatal("case without assertion following input accepted")
	}
}

func TestRuntimeOutputRejectsFalseSuccess(t *testing.T) {
	suite := runtimeSuiteFixture()
	out := runtimeOutput{Results: []runtimeCaseResult{{ID: "movement", Status: "passed", Steps: []runtimeStepResult{
		{Index: 0, Status: "passed"},
		{Index: 1, Status: "passed", Observed: "moved"},
	}}}}
	if status, err := validateRuntimeOutput(suite, out); err != nil || status != "passed" {
		t.Fatalf("valid report rejected: %s %v", status, err)
	}
	out.Results[0].Steps[1].Observed = "unchanged"
	if _, err := validateRuntimeOutput(suite, out); err == nil {
		t.Fatal("accepted assertion without matching visible text")
	}
	out.Results[0].Steps = out.Results[0].Steps[:1]
	if _, err := validateRuntimeOutput(suite, out); err == nil {
		t.Fatal("accepted incomplete successful report")
	}
}

func TestDockerVerifierIsolatedArguments(t *testing.T) {
	image := "local/verifier@sha256:" + strings.Repeat("a", 64)
	if !verifierImagePattern.MatchString(image) || verifierImagePattern.MatchString("local/verifier:latest") {
		t.Fatal("invalid image digest policy")
	}
	args := strings.Join(dockerVerifierArgs(image, "test"), " ")
	for _, required := range []string{"--network none", "--read-only", "--cap-drop ALL", "--user 1000:1000", "--pull never", "--entrypoint node"} {
		if !strings.Contains(args, required) {
			t.Fatalf("missing isolation argument %s", required)
		}
	}
	for _, arg := range dockerVerifierArgs(image, "test") {
		switch arg {
		case "--privileged", "--mount", "-v", "--volume":
			t.Fatalf("unsafe verifier flag: %s", arg)
		}
	}
}

func TestTrustedBrowserVerifierSyntax(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is not installed")
	}
	cmd := exec.Command(node, "--check")
	cmd.Stdin = strings.NewReader(trustedBrowserVerifier)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("trusted browser verifier syntax: %v: %s", err, output)
	}
}
