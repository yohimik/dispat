#!/usr/bin/env bash
set -euo pipefail
umask 022
export PYTHONDONTWRITEBYTECODE=1
exec python3 "$(dirname "$0")/job.py" "$@"
