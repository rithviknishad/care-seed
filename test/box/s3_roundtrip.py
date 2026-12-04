# Run inside care-api: put an object with Care's internal S3 config, print a presigned GET URL
# made with Care's external config (what browsers get).
import boto3
from care.utils.csp.config import BucketType, get_client_config

for kind in (BucketType.PATIENT, BucketType.FACILITY):
    internal, bucket = get_client_config(kind, external=False)
    external, _ = get_client_config(kind, external=True)
    boto3.client("s3", **internal).put_object(Bucket=bucket, Key="seed-test.txt", Body=b"hello from seed\n")
    url = boto3.client("s3", **external).generate_presigned_url(
        "get_object", Params={"Bucket": bucket, "Key": "seed-test.txt"}, ExpiresIn=300
    )
    print(kind.name, url)
