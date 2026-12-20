// Package snsgw Amazon SNSのモバイルプッシュで kaeruyo.Pusher を実装する
package snsgw

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sns/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

// API 使うSNSの操作だけを集めたもの
type API interface {
	CreatePlatformEndpoint(context.Context, *sns.CreatePlatformEndpointInput, ...func(*sns.Options)) (*sns.CreatePlatformEndpointOutput, error)
	GetEndpointAttributes(context.Context, *sns.GetEndpointAttributesInput, ...func(*sns.Options)) (*sns.GetEndpointAttributesOutput, error)
	SetEndpointAttributes(context.Context, *sns.SetEndpointAttributesInput, ...func(*sns.Options)) (*sns.SetEndpointAttributesOutput, error)
	Publish(context.Context, *sns.PublishInput, ...func(*sns.Options)) (*sns.PublishOutput, error)
}

type Gateway struct {
	api  API
	apps map[kaeruyo.Platform]string
}

func New(api API, iosAppARN, iosProdAppARN, androidAppARN string) *Gateway {
	return &Gateway{
		api:  api,
		apps: map[kaeruyo.Platform]string{kaeruyo.IOS: iosAppARN, kaeruyo.IOSProduction: iosProdAppARN, kaeruyo.Android: androidAppARN},
	}
}

func (g *Gateway) CreateEndpoint(ctx context.Context, p kaeruyo.Platform, token string) (string, error) {
	ep, err := g.api.CreatePlatformEndpoint(ctx, &sns.CreatePlatformEndpointInput{
		PlatformApplicationArn: new(g.apps[p]),
		Token:                  new(token),
	})
	if err != nil {
		return "", fmt.Errorf("create endpoint: %w", err)
	}
	arn := *ep.EndpointArn
	// APNs/FCM may disable an endpoint after a failed delivery; re-registering the same token must revive it.
	if err := g.enable(ctx, arn); err != nil {
		return "", err
	}
	return arn, nil
}

func (g *Gateway) enable(ctx context.Context, arn string) error {
	attrs, err := g.api.GetEndpointAttributes(ctx, &sns.GetEndpointAttributesInput{EndpointArn: new(arn)})
	if err != nil {
		return fmt.Errorf("get endpoint: %w", err)
	}
	if attrs.Attributes["Enabled"] == "true" {
		return nil
	}
	if _, err := g.api.SetEndpointAttributes(ctx, &sns.SetEndpointAttributesInput{
		EndpointArn: new(arn),
		Attributes:  map[string]string{"Enabled": "true"},
	}); err != nil {
		return fmt.Errorf("enable endpoint: %w", err)
	}
	return nil
}

type alert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type apnsPayload struct {
	Aps struct {
		Alert alert  `json:"alert"`
		Sound string `json:"sound"`
	} `json:"aps"`
}

type fcmPayload struct {
	FcmV1Message struct {
		Message struct {
			Notification alert `json:"notification"`
			Android      struct {
				Priority string `json:"priority"`
			} `json:"android"`
		} `json:"message"`
	} `json:"fcmV1Message"`
}

// Push 1つのエンドポイントへ届ける。無効なエンドポイントは kaeruyo.ErrEndpointDisabled で知らせる
func (g *Gateway) Push(ctx context.Context, endpointARN string, n kaeruyo.Notification) error {
	msg, err := message(n)
	if err != nil {
		return err
	}
	_, err = g.api.Publish(ctx, &sns.PublishInput{
		TargetArn:        new(endpointARN),
		MessageStructure: new("json"),
		Message:          new(msg),
	})
	if _, ok := errors.AsType[*types.EndpointDisabledException](err); ok {
		return fmt.Errorf("publish: %w", kaeruyo.ErrEndpointDisabled)
	}
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	return nil
}

func message(n kaeruyo.Notification) (string, error) {
	a := alert{Title: n.Title, Body: n.Body}
	var ap apnsPayload
	ap.Aps.Alert, ap.Aps.Sound = a, "default"
	var fp fcmPayload
	fp.FcmV1Message.Message.Notification, fp.FcmV1Message.Message.Android.Priority = a, "high"
	apns, errA := json.Marshal(ap)
	gcm, errG := json.Marshal(fp)
	// SNS requires each protocol value to be a JSON string, not a nested object.
	out, errM := json.Marshal(map[string]string{"default": n.Body, "APNS_SANDBOX": string(apns), "APNS": string(apns), "GCM": string(gcm)})
	// json/v2 rejects invalid UTF-8, the only way these marshals can fail.
	if err := errors.Join(errA, errG, errM); err != nil {
		return "", fmt.Errorf("message: %w", err)
	}
	return string(out), nil
}
