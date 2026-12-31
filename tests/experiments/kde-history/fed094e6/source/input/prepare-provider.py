#!/usr/bin/env python3
from pathlib import Path
import sys
from provider import prepare
prepare(Path(sys.argv[1]), Path(sys.argv[2]))
