# KDE compilation fleet

Run via the host runner in this directory. Each sample gets three disposable Git
wrappers and one file-URL mailbox, plus a distinct private job directory for
the provider and each single-slot worker. The host passes the input lock to
`fleet.py prepare`. Each task compares the mounted lock against its tracked
descriptor before starting the pinned stock job. The lock is
`/inputs/lock-small.json` for the small row and `/inputs/lock-large.json`
for the large row. If the host sets `KDE_INPUT_LOCK`, it must name the same
row-specific path that the stock job opens. Both workers can build either
consumer. A sample needs one consumer on each worker and overlapping builds.

The provider places the complete staged tree and its KDE manifest together in
the declared `kde-supply` build output. The worker receives it in the composed
checkout through dispat's verified build inputs. The wrapper then copies the
tree to that job's private `provider` directory for the stock job to serve and
check. Worker job directories and the original provider staging area stay private.

The entry process preserves CLI logs and timestamps their receipt with the
monotonic clock. `orchestrator-invocation.json` begins at the release CLI launch.
The `release plan ready` observation ends the observed planning interval.
Worker `inputs installed` observations establish completed native validation
and installation. The local staging spans measure the subsequent wrapper
copy. Host pack measurements and the stock witness supply separate transfer
and consumption evidence.

Use the host runner to start and stop all three containers. For a disposable
synthetic direct-loopback test, omit the input lock, prepare the wrappers, start
`fleet.py worker worker-a` and `fleet.py worker worker-b`, then launch
`fleet.py orchestrator https://127.0.0.1:8443`. Let the orchestrator finish
before terminating the workers. Override `KDE_FLEET_ROOT`, `KDE_FLEET_SCRIPT`,
`KDE_STOCK_JOB`, `KDE_DISPAT` and each node's `KDE_JOB_ROOT` with absolute
private paths.
