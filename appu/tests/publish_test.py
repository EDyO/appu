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
