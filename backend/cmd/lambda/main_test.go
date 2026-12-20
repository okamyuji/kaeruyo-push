package main

import (
	"log/slog"
	"strings"
	"testing"
)

var required = []string{"TABLE_NAME", "IOS_APP_ARN", "IOS_PROD_APP_ARN", "ANDROID_APP_ARN"}

func setAll(t *testing.T) {
	for _, k := range required {
		t.Setenv(k, "arn:"+k)
	}
	t.Setenv("AWS_REGION", "ap-northeast-1")
}

func TestSetupFailsFastOnMissingEnvironment(t *testing.T) {
	for _, missing := range required {
		t.Run(missing, func(t *testing.T) {
			setAll(t)
			t.Setenv(missing, "")
			if _, err := setup(t.Context(), slog.Default()); err == nil || !strings.Contains(err.Error(), missing) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestSetupBuildsHandler(t *testing.T) {
	setAll(t)
	if h, err := setup(t.Context(), slog.Default()); err != nil || h == nil {
		t.Fatalf("got %v, %v", h, err)
	}
}

func TestSetupReportsAWSConfigFailure(t *testing.T) {
	setAll(t)
	t.Setenv("AWS_PROFILE", "kaeruyo-no-such-profile")
	if _, err := setup(t.Context(), slog.Default()); err == nil || !strings.Contains(err.Error(), "load aws config") {
		t.Fatalf("got %v", err)
	}
}

func TestRunStartsLambdaWithHandler(t *testing.T) {
	setAll(t)
	var started handlerFunc
	if code := run(t.Context(), slog.Default(), func(h handlerFunc) { started = h }); code != 0 || started == nil {
		t.Fatalf("code %d started %v", code, started)
	}
}

func TestRunExitsNonZeroWithoutStartingOnSetupFailure(t *testing.T) {
	setAll(t)
	t.Setenv("TABLE_NAME", "")
	var logs strings.Builder
	started := false
	code := run(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), func(handlerFunc) { started = true })
	if code != 1 || started || !strings.Contains(logs.String(), "TABLE_NAME") {
		t.Fatalf("code %d started %v logs %q", code, started, logs.String())
	}
}
