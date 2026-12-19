// Package snsgw Amazon SNSのモバイルプッシュで kaeruyo.Gateway を実装する
package snsgw

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sns/types"

	"github.com/okamyuji/kaeruyo-push/backend/internal/kaeruyo"
)

// API 使うSNSの操作だけを集めたもの
type API interface {
	CreatePlatformEndpoint(context.Context, *sns.CreatePlatformEndpointInput, ...func(*sns.Options)) (*sns.CreatePlatformEndpointOutput, error)
	GetEndpointAttributes(context.Context, *sns.GetEndpointAttributesInput, ...func(*sns.Options)) (*sns.GetEndpointAttributesOutput, error)
	SetEndpointAttributes(context.Context, *sns.SetEndpointAttributesInput, ...func(*sns.Options)) (*sns.SetEndpointAttributesOutput, error)
	Subscribe(context.Context, *sns.SubscribeInput, ...func(*sns.Options)) (*sns.SubscribeOutput, error)
	Publish(context.Context, *sns.PublishInput, ...func(*sns.Options)) (*sns.PublishOutput, error)
}

type Gateway struct {
	api      API
	topicARN string
	apps     map[kaeruyo.Platform]string
}

func New(api API, topicARN, iosAppARN, androidAppARN string) *Gateway {
	return &Gateway{
		api:      api,
		topicARN: topicARN,
		apps:     map[kaeruyo.Platform]string{kaeruyo.IOS: iosAppARN, kaeruyo.Android: androidAppARN},
	}
}

func (g *Gateway) RegisterDevice(ctx context.Context, p kaeruyo.Platform, token string) (string, error) {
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
	filter, err := json.Marshal(filterPolicy{Sender: []anythingBut{{arn}}})
	if err != nil {
		return "", fmt.Errorf("filter policy: %w", err)
	}
	// Subscribe is idempotent for the same topic, endpoint and attributes, so re-registration adds no duplicate.
	if _, err := g.api.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn:              new(g.topicARN),
		Protocol:              new("application"),
		Endpoint:              new(arn),
		Attributes:            map[string]string{"FilterPolicy": string(filter), "FilterPolicyScope": "MessageAttributes"},
		ReturnSubscriptionArn: true,
	}); err != nil {
		return "", fmt.Errorf("subscribe: %w", err)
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

type filterPolicy struct {
	Sender []anythingBut `json:"sender"`
}

type anythingBut struct {
	AnythingBut string `json:"anything-but"`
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

func (g *Gateway) Broadcast(ctx context.Context, senderARN string, n kaeruyo.Notification) (string, error) {
	msg, err := message(n)
	if err != nil {
		return "", err
	}
	out, err := g.api.Publish(ctx, &sns.PublishInput{
		TopicArn:          new(g.topicARN),
		MessageStructure:  new("json"),
		Message:           new(msg),
		MessageAttributes: map[string]types.MessageAttributeValue{"sender": {DataType: new("String"), StringValue: new(senderARN)}},
	})
	if err != nil {
		return "", fmt.Errorf("publish: %w", err)
	}
	return *out.MessageId, nil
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

// OwnsEndpoint 送信者ARNがこのアプリのエンドポイントかを見る。他人のARNを騙った送信を拒むため
func (g *Gateway) OwnsEndpoint(arn string) bool {
	for _, app := range g.apps {
		prefix := strings.Replace(app, ":app/", ":endpoint/", 1) + "/"
		if id, ok := strings.CutPrefix(arn, prefix); ok && id != "" {
			return true
		}
	}
	return false
}
