import json
from datetime import datetime, timezone

import pytest
from botocore.stub import Stubber

import handler

ACCOUNT = "123456789012"
IOS_APP = f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:app/APNS_SANDBOX/kaeruyo-ios"
ANDROID_APP = f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:app/GCM/kaeruyo-android"
TOPIC = f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:kaeruyo"
IOS_ENDPOINT = f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:endpoint/APNS_SANDBOX/kaeruyo-ios/1111"
ANDROID_ENDPOINT = f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:endpoint/GCM/kaeruyo-android/2222"
HEX_TOKEN = "0aff" * 16
FIXED_NOW = datetime(2026, 12, 20, 9, 5, tzinfo=timezone.utc)


@pytest.fixture(autouse=True)
def env(monkeypatch):
    monkeypatch.setenv("TOPIC_ARN", TOPIC)
    monkeypatch.setenv("IOS_APP_ARN", IOS_APP)
    monkeypatch.setenv("ANDROID_APP_ARN", ANDROID_APP)


@pytest.fixture
def stub():
    with Stubber(handler.sns) as s:
        yield s
        s.assert_no_pending_responses()


def event(resource, body):
    raw = body if isinstance(body, str) or body is None else json.dumps(body)
    return {"resource": resource, "httpMethod": "POST", "body": raw}


def call(resource, body, now=FIXED_NOW):
    res = handler.lambda_handler(event(resource, body), None, now=now)
    return res["statusCode"], json.loads(res["body"])


def expect_register(stub, app_arn, token, endpoint, enabled="true"):
    stub.add_response(
        "create_platform_endpoint",
        {"EndpointArn": endpoint},
        {"PlatformApplicationArn": app_arn, "Token": token},
    )
    stub.add_response(
        "get_endpoint_attributes",
        {"Attributes": {"Enabled": enabled, "Token": token}},
        {"EndpointArn": endpoint},
    )
    if enabled != "true":
        stub.add_response(
            "set_endpoint_attributes",
            {},
            {"EndpointArn": endpoint, "Attributes": {"Enabled": "true"}},
        )
    stub.add_response(
        "subscribe",
        {"SubscriptionArn": f"{TOPIC}:sub"},
        {
            "TopicArn": TOPIC,
            "Protocol": "application",
            "Endpoint": endpoint,
            "Attributes": {
                "FilterPolicy": json.dumps({"sender": [{"anything-but": endpoint}]}),
                "FilterPolicyScope": "MessageAttributes",
            },
            "ReturnSubscriptionArn": True,
        },
    )


def test_register_ios_creates_endpoint_and_subscribes_with_filter(stub):
    expect_register(stub, IOS_APP, HEX_TOKEN, IOS_ENDPOINT)
    status, body = call("/devices", {"platform": "ios", "token": HEX_TOKEN})
    assert (status, body) == (200, {"endpointArn": IOS_ENDPOINT})


def test_register_reenables_disabled_endpoint(stub):
    expect_register(stub, IOS_APP, HEX_TOKEN, IOS_ENDPOINT, enabled="false")
    status, _ = call("/devices", {"platform": "ios", "token": HEX_TOKEN})
    assert status == 200


def test_register_android_uses_android_app(stub):
    token = "fcm:Token_with-symbols"
    expect_register(stub, ANDROID_APP, token, ANDROID_ENDPOINT)
    status, body = call("/devices", {"platform": "android", "token": token})
    assert (status, body) == (200, {"endpointArn": ANDROID_ENDPOINT})


@pytest.mark.parametrize(
    "body,error",
    [
        ({"platform": "ios", "token": "xyz" * 22}, "ios token must be hex"),
        ({"platform": "ios", "token": "0AFF" * 16 + " "}, "ios token must be hex"),
        ({"platform": "windows", "token": HEX_TOKEN}, "platform must be ios or android"),
        ({"platform": "ios", "token": ""}, "token must be 1-4096 characters"),
        ({"platform": "android", "token": "a" * 4097}, "token must be 1-4096 characters"),
    ],
)
def test_register_rejects_invalid_input(body, error):
    assert call("/devices", body) == (400, {"error": error})


@pytest.mark.parametrize("length", [1, 4096])
def test_register_accepts_token_length_boundaries(stub, length):
    token = "a" * length
    expect_register(stub, ANDROID_APP, token, ANDROID_ENDPOINT)
    assert call("/devices", {"platform": "android", "token": token})[0] == 200


def test_register_accepts_uppercase_hex_ios_token(stub):
    token = "0AFF" * 16
    expect_register(stub, IOS_APP, token, IOS_ENDPOINT)
    assert call("/devices", {"platform": "ios", "token": token})[0] == 200


@pytest.fixture
def published():
    captured = {}

    def capture(params, **_):
        captured.update(params)

    handler.sns.meta.events.register("provide-client-params.sns.Publish", capture)
    yield captured
    handler.sns.meta.events.unregister("provide-client-params.sns.Publish", capture)


def test_send_publishes_json_structure_with_sender_attribute(stub, published):
    stub.add_response("publish", {"MessageId": "m-1"}, None)
    status, body = call("/kaeruyo", {"endpointArn": ANDROID_ENDPOINT, "name": "ゆうじ"})
    assert (status, body) == (200, {"messageId": "m-1"})
    params = published
    assert params["TopicArn"] == TOPIC
    assert params["MessageStructure"] == "json"
    assert params["MessageAttributes"] == {
        "sender": {"DataType": "String", "StringValue": ANDROID_ENDPOINT}
    }
    message = json.loads(params["Message"])
    text = "ゆうじが今から帰ります（18:05）"
    assert message["default"] == text
    for key in ("APNS_SANDBOX", "APNS"):
        aps = json.loads(message[key])["aps"]
        assert aps == {"alert": {"title": "帰るよ", "body": text}, "sound": "default"}
    fcm = json.loads(message["GCM"])["fcmV1Message"]["message"]
    assert fcm["notification"] == {"title": "帰るよ", "body": text}
    assert fcm["android"] == {"priority": "high"}


def test_send_accepts_ios_endpoint(stub):
    stub.add_response("publish", {"MessageId": "m-2"}, None)
    assert call("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": "a"})[0] == 200


def test_send_formats_time_in_jst_across_midnight(stub, published):
    stub.add_response("publish", {"MessageId": "m-3"}, None)
    call("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": "a"},
         now=datetime(2026, 12, 20, 15, 0, tzinfo=timezone.utc))
    assert json.loads(published["Message"])["default"] == "aが今から帰ります（00:00）"


@pytest.mark.parametrize(
    "arn",
    [
        f"arn:aws:sns:ap-northeast-1:999999999999:endpoint/APNS_SANDBOX/kaeruyo-ios/1111",
        f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:endpoint/APNS_SANDBOX/other-app/1111",
        f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:endpoint/APNS_SANDBOX/kaeruyo-ios/",
        f"arn:aws:sns:ap-northeast-1:{ACCOUNT}:endpoint/APNS_SANDBOX/kaeruyo-ios-evil/1111",
        IOS_APP,
        TOPIC,
    ],
)
def test_send_rejects_arn_of_other_app_or_account(arn):
    status, res = call("/kaeruyo", {"endpointArn": arn, "name": "a"})
    assert (status, res) == (400, {"error": "endpointArn is not a kaeruyo endpoint"})


@pytest.mark.parametrize("name", ["a" * 20, "😀" * 20])
def test_name_accepts_up_to_20_code_points(stub, name):
    stub.add_response("publish", {"MessageId": "m"}, None)
    assert call("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": name})[0] == 200


@pytest.mark.parametrize("name", ["", "a" * 21, "😀" * 21])
def test_name_rejects_empty_and_over_20_code_points(name):
    res = call("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": name})
    assert res == (400, {"error": "name must be 1-20 characters"})


@pytest.mark.parametrize(
    "resource,body,error",
    [
        ("/devices", "{not json", "body must be JSON"),
        ("/devices", "", "body must be a JSON object"),
        ("/devices", None, "body must be a JSON object"),
        ("/devices", "[]", "body must be a JSON object"),
        ("/devices", {"platform": "ios"}, "token must be a string"),
        ("/devices", {"platform": "ios", "token": 123}, "token must be a string"),
        ("/kaeruyo", {"endpointArn": IOS_ENDPOINT}, "name must be a string"),
        ("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": None}, "name must be a string"),
    ],
)
def test_malformed_body_returns_400(resource, body, error):
    assert call(resource, body) == (400, {"error": error})


def test_sns_error_on_register_returns_502_without_details(stub, caplog):
    stub.add_client_error("create_platform_endpoint", "InvalidParameter", "secret detail")
    res = handler.lambda_handler(event("/devices", {"platform": "ios", "token": HEX_TOKEN}), None)
    assert res["statusCode"] == 502
    assert json.loads(res["body"]) == {"error": "upstream"}
    assert "secret detail" not in res["body"]
    record = caplog.records[-1]
    assert record.getMessage() == "SNS call failed"
    assert record.exc_info is not None


def test_sns_error_on_send_returns_502(stub):
    stub.add_client_error("publish", "EndpointDisabled", "x")
    status, body = call("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": "a"})
    assert (status, body) == (502, {"error": "upstream"})


def test_response_is_json_with_content_type():
    res = handler.lambda_handler(event("/nope", {}), None)
    assert res["statusCode"] == 404
    assert res["headers"] == {"Content-Type": "application/json"}
    assert json.loads(res["body"]) == {"error": "not found"}


def test_default_now_is_current_time(stub, published, monkeypatch):
    fixed = datetime(2026, 12, 20, 0, 30, tzinfo=timezone.utc)

    class FakeDatetime(datetime):
        @classmethod
        def now(cls, tz=None):
            assert tz is not None, "current time must be timezone-aware"
            return fixed.astimezone(tz)

    monkeypatch.setattr(handler, "datetime", FakeDatetime)
    stub.add_response("publish", {"MessageId": "m"}, None)
    handler.lambda_handler(event("/kaeruyo", {"endpointArn": IOS_ENDPOINT, "name": "a"}), None)
    assert json.loads(published["Message"])["default"] == "aが今から帰ります（09:30）"
