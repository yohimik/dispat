# KDE small graph measurement source

[The small graph record](../../records/kde/record.json) identifies the commit that
ran the measurement. The 42 files in [source/](source/) preserve its
`tests/experiments/kde/` tree, including executable modes and tests. The
[active harness](../../kde/) has different verification, timeout and transfer
rules. Keep this archive outside its imports, mounts and test discovery.

## Original checkout

The measured revision is `fed094e6e41186d99b73244daec2ac1a1633c9e7`.
Its repository tree is `4e0ea77bd9a4c5cdfb716a880ab60ec1105393fd`.
Its harness subtree is `c462f51e8b2c3975bf2903e7a74d3df69742a385`.
The driver verifies a clean harness at its original path and checks HEAD.
Running the files here would give a different checkout identity. Reproduction
requires that original checkout, the frozen VM and inputs, the recorded binary
and the matching helpers.

| Revision in order | Change |
| --- | --- |
| `5f498084be07bce0a04389c4d4daa7e78e975b2d` | Prune completed measurement payloads |
| `4bd62cafcab31f0e377202ddcfe2d7acd8dcf25f` | Reap children and bound attempts |
| `46c70feee59b5a544ae74053d9c9d272ac54bf0d` | Classify orderly relay shutdowns |
| `fed094e6e41186d99b73244daec2ac1a1633c9e7` | Distinguish provider packs from later references |

## Evidence

[The input lock](../../records/kde/inputs.json) and [record checksums](../../records/kde/SHA256SUMS)
cover the published data. The independent small graph audit accepted 18
samples and six qualification controls with zero failed attempts. Its receipt
SHA-256 was `d98190971f4048d84818b4ad5eb70e0a78953e77c8a7b1f55433a0fbe2c7d7ce`.

The following SHA-256 values identify the original transfer archive, the five
helper files sent alongside the checkout and the audit file.

```text
09629802de767a56b3782bc65cbf4551009efcf6ef127cfab20f7542f18a832e  z0-host.tar.gz
379425f74e8d5670ccfcee65f738c55a97564c0d9009803011b075cd03e3813c  helpers/adapt-kde.py
e8d68b90c0c5e96ba2603169d10a3ba79b9d2d1201a670ef95e440227724585f  helpers/audit.py
fef9e718d1dd3c28fc15d5095079519756aa0f200d427428bb7bd80398d899d5  helpers/frozen-mirror-check.py
a84fefaf6c93eb9753fddf61dd52c7781de17c0fe15d349892e242c72ac217f8  helpers/preflight.py
33850b62b119a59eca99274c674af3f983b29eac90c3f6c713343e04d0c5933f  helpers/reconcile.py
12094e232c43688bdbf2732829bca57eb4cb470c34dd503113c089ce745b710c  audit-small.json
```
