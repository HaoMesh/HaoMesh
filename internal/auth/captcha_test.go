package auth

import (
	"strings"
	"testing"
)

func TestCaptchaGenerateOutput(t *testing.T) {
	svc := NewCaptchaService()
	c, err := svc.Generate()
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	if c.ID == "" {
		t.Fatal("captcha id is empty")
	}
	if !strings.HasPrefix(c.Image, "data:image/png;base64,") {
		t.Fatalf("image prefix mismatch: %q", c.Image)
	}
}

func TestCaptchaVerifyLowercase(t *testing.T) {
	svc := NewCaptchaService()
	c, err := svc.Generate()
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	answer := svc.PeekAnswerForTest(c.ID)
	if answer == "" {
		t.Fatal("peek answer empty")
	}
	if !svc.Verify(c.ID, strings.ToLower(answer)) {
		t.Fatal("lowercase answer should pass")
	}
}

func TestCaptchaVerifyReplay(t *testing.T) {
	svc := NewCaptchaService()
	c, err := svc.Generate()
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	answer := svc.PeekAnswerForTest(c.ID)
	if !svc.Verify(c.ID, answer) {
		t.Fatal("first verify should pass")
	}
	if svc.Verify(c.ID, answer) {
		t.Fatal("replay verify should fail")
	}
}

func TestCaptchaVerifyEmpty(t *testing.T) {
	svc := NewCaptchaService()
	if svc.Verify("", "") {
		t.Fatal("empty id/answer should fail")
	}
	if svc.Verify("nonexistent", "ABCD") {
		t.Fatal("nonexistent id should fail")
	}
}
