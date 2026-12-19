import json
import logging
import os
import re
from datetime import datetime, timedelta, timezone

import boto3
from botocore.exceptions import BotoCoreError, ClientError

logger = logging.getLogger()
logger.setLevel(logging.INFO)

sns = boto3.client("sns", region_name=os.environ.get("AWS_REGION", "ap-northeast-1"))

JST = timezone(timedelta(hours=9))
TITLE = "帰るよ"
MAX_TOKEN = 4096
MAX_NAME = 20
HEX = re.compile(r"[0-9a-fA-F]+")


class ValidationError(Exception):
    pass


def response(status, body):
    return {
        "statusCode": status,
        "headers": {"Content-Type": "application/json"},
        "body": json.dumps(body),
    }


def parse_body(event):
    try:
        body = json.loads(event.get("body") or "null")
    except json.JSONDecodeError:
        raise ValidationError("body must be JSON") from None
    if not isinstance(body, dict):
        raise ValidationError("body must be a JSON object")
    return body


def string_field(body, key):
    value = body.get(key)
    if not isinstance(value, str):
        raise ValidationError(f"{key} must be a string")
    return value


def app_arns():
    return {"ios": os.environ["IOS_APP_ARN"], "android": os.environ["ANDROID_APP_ARN"]}


def validate_register(body):
    platform = string_field(body, "platform")
    token = string_field(body, "token")
    apps = app_arns()
    if platform not in apps:
        raise ValidationError("platform must be ios or android")
    if not 1 <= len(token) <= MAX_TOKEN:
        raise ValidationError(f"token must be 1-{MAX_TOKEN} characters")
    if platform == "ios" and not HEX.fullmatch(token):
        raise ValidationError("ios token must be hex")
    return apps[platform], token


def validate_send(body):
    endpoint_arn = string_field(body, "endpointArn")
    name = string_field(body, "name")
    # endpoint ARN = app ARN with ":app/" replaced by ":endpoint/", plus "/<id>"
    prefixes = [arn.replace(":app/", ":endpoint/") + "/" for arn in app_arns().values()]
    if not any(endpoint_arn.startswith(p) and len(endpoint_arn) > len(p) for p in prefixes):
        raise ValidationError("endpointArn is not a kaeruyo endpoint")
    if not 1 <= len(name) <= MAX_NAME:
        raise ValidationError(f"name must be 1-{MAX_NAME} characters")
    return endpoint_arn, name


def register(app_arn, token):
    endpoint_arn = sns.create_platform_endpoint(
        PlatformApplicationArn=app_arn, Token=token
    )["EndpointArn"]
    attrs = sns.get_endpoint_attributes(EndpointArn=endpoint_arn)["Attributes"]
    if attrs.get("Enabled") != "true":
        sns.set_endpoint_attributes(EndpointArn=endpoint_arn, Attributes={"Enabled": "true"})
    sns.subscribe(
        TopicArn=os.environ["TOPIC_ARN"],
        Protocol="application",
        Endpoint=endpoint_arn,
        Attributes={
            "FilterPolicy": json.dumps({"sender": [{"anything-but": endpoint_arn}]}),
            "FilterPolicyScope": "MessageAttributes",
        },
        ReturnSubscriptionArn=True,
    )
    return endpoint_arn


def build_message(name, now):
    text = f"{name}が今から帰ります（{now.astimezone(JST):%H:%M}）"
    aps = json.dumps({"aps": {"alert": {"title": TITLE, "body": text}, "sound": "default"}})
    fcm = json.dumps(
        {
            "fcmV1Message": {
                "message": {
                    "notification": {"title": TITLE, "body": text},
                    "android": {"priority": "high"},
                }
            }
        }
    )
    # SNS requires each protocol value to be a JSON string, not a nested object.
    return json.dumps({"default": text, "APNS_SANDBOX": aps, "APNS": aps, "GCM": fcm})


def send(endpoint_arn, name, now):
    return sns.publish(
        TopicArn=os.environ["TOPIC_ARN"],
        MessageStructure="json",
        Message=build_message(name, now),
        MessageAttributes={"sender": {"DataType": "String", "StringValue": endpoint_arn}},
    )["MessageId"]


def lambda_handler(event, context, now=None):
    resource = event.get("resource")
    try:
        if resource == "/devices":
            return response(200, {"endpointArn": register(*validate_register(parse_body(event)))})
        if resource == "/kaeruyo":
            endpoint_arn, name = validate_send(parse_body(event))
            return response(200, {"messageId": send(endpoint_arn, name, now or datetime.now(timezone.utc))})
        return response(404, {"error": "not found"})
    except ValidationError as e:
        return response(400, {"error": str(e)})
    except (ClientError, BotoCoreError):
        logger.exception("SNS call failed")
        return response(502, {"error": "upstream"})
