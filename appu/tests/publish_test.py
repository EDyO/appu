import boto3
import pytest
from botocore.exceptions import ClientError

from publish import upload_file


class MockS3Client(object):
    def __init__(self):
        self.upload_calls = []

    def upload_file(self, file_name, bucket, object_name, ExtraArgs=None):
        self.upload_calls.append({
            'file_name': file_name,
            'bucket': bucket,
            'object_name': object_name,
            'ExtraArgs': ExtraArgs,
        })
        if bucket == "private-bucket":
            raise ClientError(
                {'Error':
                 {'Code': 'AccessDenied',
                  'Message': 'Access Denied'}},
                'PutObject',
            )


upload_file_cases = [
    ("podcast/episode.mp3", "existing-bucket", "podcast/episode.mp3", True),
    ("podcast/episode.mp3", "private-bucket", "podcast/episode.mp3", False),
]


@pytest.mark.parametrize(
    "file_name, bucket, object_name, expected_result",
    upload_file_cases,
)
def test_upload_file(
        file_name,
        bucket,
        object_name,
        expected_result,
        caplog,
):
    s3_client = MockS3Client()
    result = upload_file(file_name, bucket, object_name, s3_client)
    if not expected_result:
        assert "rror" in caplog.text
    else:
        assert s3_client.upload_calls[0]['ExtraArgs'] == {
            'ContentType': 'audio/mpeg',
        }
    assert result == expected_result


def test_upload_file_defaults_object_name_to_file_name():
    s3_client = MockS3Client()

    result = upload_file("podcast/episode.mp3", "existing-bucket", s3_client=s3_client)

    assert result is True
    assert s3_client.upload_calls[0]["object_name"] == "podcast/episode.mp3"
    assert s3_client.upload_calls[0]["ExtraArgs"] == {
        "ContentType": "audio/mpeg",
    }


def test_upload_file_creates_default_client(monkeypatch):
    s3_client = MockS3Client()
    monkeypatch.setattr("publish.boto3.client", lambda service: s3_client)

    result = upload_file("podcast/episode.mp3", "existing-bucket")

    assert result is True
    assert s3_client.upload_calls[0]["file_name"] == "podcast/episode.mp3"
    assert s3_client.upload_calls[0]["bucket"] == "existing-bucket"
    assert s3_client.upload_calls[0]["ExtraArgs"] == {
        "ContentType": "audio/mpeg",
    }


def test_upload_file_omits_extra_args_for_non_mp3():
    s3_client = MockS3Client()

    result = upload_file(
        "feed.xml",
        "existing-bucket",
        "feed.xml",
        s3_client,
    )

    assert result is True
    assert s3_client.upload_calls[0]["ExtraArgs"] is None


def test_upload_file_sets_mp3_content_type_from_object_name():
    s3_client = MockS3Client()

    result = upload_file(
        "podcast/episode.bin",
        "existing-bucket",
        "podcast/episode.mp3",
        s3_client,
    )

    assert result is True
    assert s3_client.upload_calls[0]["ExtraArgs"] == {
        "ContentType": "audio/mpeg",
    }


def test_default_s3_client_keeps_aws_endpoint_when_unset(monkeypatch):
    monkeypatch.delenv("AWS_ENDPOINT_URL", raising=False)
    monkeypatch.delenv("AWS_ENDPOINT_URL_S3", raising=False)
    monkeypatch.setenv("AWS_ACCESS_KEY_ID", "testing")
    monkeypatch.setenv("AWS_SECRET_ACCESS_KEY", "testing")
    monkeypatch.setenv("AWS_EC2_METADATA_DISABLED", "true")

    client = boto3.client("s3", region_name="eu-central-1")

    assert "amazonaws.com" in client.meta.endpoint_url


def test_s3_client_honors_aws_endpoint_url(monkeypatch):
    monkeypatch.setenv("AWS_ENDPOINT_URL", "http://127.0.0.1:19000")
    monkeypatch.setenv("AWS_ACCESS_KEY_ID", "testing")
    monkeypatch.setenv("AWS_SECRET_ACCESS_KEY", "testing")
    monkeypatch.setenv("AWS_EC2_METADATA_DISABLED", "true")

    client = boto3.client("s3", region_name="eu-central-1")

    assert client.meta.endpoint_url == "http://127.0.0.1:19000"
