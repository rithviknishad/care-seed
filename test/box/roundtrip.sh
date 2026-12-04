#!/bin/bash
# Backup/restore round trip inside a test box: back up, change data, restore, compare.
set -euo pipefail
ts="$(date +%s)"
run="rt$ts"
users() { podman exec care-db psql -U care -d care -tAc "select coalesce(string_agg(username, ',' order by username), '') from users_user where username like '${run}%'"; }
has_file() { test -f "/var/lib/care/s3/patient-bucket/$run.txt" && echo yes || echo no; }
shell() { podman exec care-api python manage.py shell -c "$1" 2>&1 | grep -v 'INFO\|objects imported' || true; }
must() { [ "$(users)" = "$1" ] || { echo "expected users [$1], got [$(users)]"; exit 1; }; }

shell "from care.users.models import User; User.objects.create(username='${run}_before', phone_number='+9190${ts: -8}')"
must "${run}_before"
shell "import boto3; from care.utils.csp.config import BucketType, get_client_config as g; c, b = g(BucketType.PATIENT, external=False); boto3.client('s3', **c).put_object(Bucket=b, Key='$run.txt', Body=b'x')"
care backup
shell "from care.users.models import User; User.objects.create(username='${run}_after', phone_number='+9191${ts: -8}')"
must "${run}_after,${run}_before"
rm -f "/var/lib/care/s3/patient-bucket/$run.txt"
echo "changed:  users=[$(users)] file=$(has_file)"
start=$(date +%s)
care restore latest --yes
echo "restore took $(( $(date +%s) - start ))s"
echo "restored: users=[$(users)] file=$(has_file)"
[ "$(users)" = "${run}_before" ] && [ "$(has_file)" = yes ] && echo "ROUND TRIP OK"
