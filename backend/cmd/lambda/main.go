package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sns"

	"github.com/okamyuji/kaeruyo-push/backend/internal/ddbstore"
	"github.com/okamyuji/kaeruyo-push/backend/internal/httpapi"
	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
	"github.com/okamyuji/kaeruyo-push/backend/internal/snsgw"
)

func main() {
	os.Exit(run(context.Background(), slog.New(slog.NewJSONHandler(os.Stderr, nil)), func(h handlerFunc) { lambda.Start(h) }))
}

type handlerFunc = func(context.Context, events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error)

// run lambda.Start は戻らないので、0 を返すのは start を差し替えたテストのときだけ
func run(ctx context.Context, log *slog.Logger, start func(handlerFunc)) int {
	h, err := setup(ctx, log)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	start(h.Handle)
	return 0
}

func setup(ctx context.Context, log *slog.Logger) (*httpapi.Handler, error) {
	env := map[string]string{"TABLE_NAME": "", "IOS_APP_ARN": "", "IOS_PROD_APP_ARN": "", "ANDROID_APP_ARN": ""}
	for k := range env {
		if env[k] = os.Getenv(k); env[k] == "" {
			return nil, fmt.Errorf("environment variable %s is not set", k)
		}
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	svc := kaeruyo.NewService(kaeruyo.Deps{
		Store: ddbstore.New(dynamodb.NewFromConfig(cfg), env["TABLE_NAME"]),
		Push:  snsgw.New(sns.NewFromConfig(cfg), env["IOS_APP_ARN"], env["IOS_PROD_APP_ARN"], env["ANDROID_APP_ARN"]),
		Now:   time.Now,
		NewID: rand.Text,
		Log:   log,
	})
	return httpapi.New(svc, log), nil
}
