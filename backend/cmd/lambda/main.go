package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sns"

	"github.com/okamyuji/kaeruyo-push/backend/internal/httpapi"
	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
	"github.com/okamyuji/kaeruyo-push/backend/internal/snsgw"
)

func main() {
	os.Exit(run(context.Background(), slog.New(slog.NewJSONHandler(os.Stderr, nil)), lambda.Start))
}

// run lambda.Start は戻らないので、0 を返すのは start を差し替えたテストのときだけ
func run(ctx context.Context, log *slog.Logger, start func(handler any)) int {
	h, err := setup(ctx, log)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	start(h.Handle)
	return 0
}

func setup(ctx context.Context, log *slog.Logger) (*httpapi.Handler, error) {
	env := map[string]string{"TOPIC_ARN": "", "IOS_APP_ARN": "", "ANDROID_APP_ARN": ""}
	for k := range env {
		if env[k] = os.Getenv(k); env[k] == "" {
			return nil, fmt.Errorf("environment variable %s is not set", k)
		}
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	gw := snsgw.New(sns.NewFromConfig(cfg), env["TOPIC_ARN"], env["IOS_APP_ARN"], env["ANDROID_APP_ARN"])
	return httpapi.New(kaeruyo.NewService(gw, time.Now), log), nil
}
