# Choreographers on Kubernetes {#worker-nodes-on-kubernetes}

Start a fixed choreographer pool before each release and let it stop when the work is done. An Indexed Job fits that
lifecycle: every choreographer has a known name, and pending pods can trigger node autoscaling. CPU-based pod autoscaling
does not fit because dispat fixes its choreographer list before dispatching work.

The guide below explains pool sizing, includes a Job manifest and covers credentials. Read
[distributed execution](../distributed-execution.md) first if orchestrators and choreographers are new to you.

## What fits

A choreographer uses Git to reach the repository and sends signed claims and results to the orchestrator's
authenticated HTTPS return endpoint. Both connections are outbound from the pod, so it can run behind NAT or in a
private cluster if it can reach both destinations.

Its process lifecycle fits a batch job:

- `--idle-timeout` makes it exit with code `0` after that many seconds with nothing claimed and nothing in flight,
  counted from its last activity, so a pod started for one release ends by itself and a long build never ends its own
  pod. A task whose result could not be reported does not keep the pod running, but the choreographer then exits with
  code `1`, so a Job with `restartPolicy: OnFailure` starts the pod again, counted against its `backoffLimit`. The new
  pod finds the task's slot held until its outcome is signed and, with nothing else to do, ends at its idle timeout
  with code `0`.
- A `SIGTERM` stops it as soon as the tasks it has claimed are finished, and that exit is also code `0`.
- Everything under `--state-dir` can be lost. The object cache is rebuilt, and an assignment is bound to the branch it
  arrived on, so an `emptyDir` volume is a correct state folder.

If releases are occasional, keeping dedicated choreographers running leaves them idle between jobs. Starting them for each
release lets the cluster remove their machines afterwards. How much that saves depends on the cluster's other
workloads and node provisioning policy.

Give each choreographer pod the CPU and memory one build needs. If the cluster has no room, the pod stays pending and the
cluster autoscaler or Karpenter can add a node. Once the work ends, that node can be removed. This scales machines
from pending pods without using choreographer CPU as a demand signal.

## What does not fit

A HorizontalPodAutoscaler watching choreographer CPU cannot expand the active release's choreographer pool:

- **The run authorizes its choreographers by name.** The Indexed Job below uses a fixed pool. Pod autoscaling
  alone cannot authorize additional names.
- **CPU is the wrong signal.** A choreographer is at full CPU with one build running and at full CPU with ten more waiting.
  Waiting work is visible in the repository as unclaimed coordination branches, and the orchestrator knows the amount
  exactly before it dispatches anything, because it holds the plan.
- **The reaction is slower than the work.** A metric window, a pod start, an image pull and often a new machine take
  minutes. Most releases are over by then.
- **Scaling down is destructive.** An autoscaler removes whichever pod it chooses. With the default one-attempt policy
  in this example, a lost claimed task can fail the package. Publication remains on the orchestrator.

A demand signal exists for anyone who wants to start choreographers from zero without a pipeline step: the number of
branches under `refs/heads/dispat-worker-*` in the repository being released. It is never CPU.

## How large a pool is worth having

More choreographers help only while more builds are ready than there are slots. Three facts bound the useful size:

- No run is shorter than its longest chain of tasks, whatever the number of machines.
- The widest set of builds that can be ready at the same moment is the most slots a run can use. What a consumer's
  build waits for in its provider decides that width; see
  [the provider relation](../configuration/spaces.md#the-provider-relation).
- Publications of one repository run one after another. Choreographers shorten the build part of a release, and the sum of
  the publish durations stays. With
  [`execution.overlapPublications`](../configuration/execution.md#overlappublications) the publish commands may
  overlap, and the hooks and records of the repository still add up one after another.

Use `dispat status` to inspect a typical release plan. Size the pool for the builds that can run at the same time;
choreographers beyond that point will wait idle.

## One Indexed Job per release

An Indexed Job gives every pod a stable number, which becomes the name the orchestrator addresses it by. The pods run
until they have been idle, then succeed, and the Job is finished.

The orchestrator lists the same names and waits long enough for pods and machines to appear. The snippets show the
fixed pool and include the historical `execution.role` setting. Omit that setting for current dispat and give the
release command a `--return-endpoint` URL reachable from each pod.

```yaml
execution:
  role: orchestrator
  secretEnv: DISPAT_EXECUTION_SECRET
  timeouts:
    preflight: 10m   # covers image pulls and new machines
    task: 1h
    cancel: 60s
  choreographers:
    - {name: w-0}
    - {name: w-1}
    - {name: w-2}
    - {name: w-3}
```

A link with no endpoint reaches the repository being released, `git@github.com:acme/project.git` here, and every choreographer
names that repository as its own endpoint. Protect its release branches, its release tags and the `dispat-release-lock`
tag with the host's rules, so the choreographer key can write `dispat-worker-*` coordination refs without gaining
release-record authority.

A pipeline that creates its choreographers for the run can name them on the command line instead, with `--choreographer name` on
the release, beside a file that states only the secret and the waits.

A choreographer's name is read from its configuration file, so each pod writes its own file from its index before it starts
serving:

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: dispat-workers
  namespace: release
spec:
  completionMode: Indexed
  completions: 4
  parallelism: 4
  backoffLimit: 0
  ttlSecondsAfterFinished: 600
  template:
    metadata:
      annotations:
        cluster-autoscaler.kubernetes.io/safe-to-evict: "false"
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 3600
      nodeSelector:
        kubernetes.io/arch: amd64
      securityContext:
        runAsNonRoot: true
        runAsUser: 1001
      containers:
        - name: worker
          image: registry.example.com/release/worker:1
          command: ["sh", "-c"]
          args:
            - |
              cat > /work/dispat.json <<EOF
              {
                "execution": {
                  "role": "worker",
                  "name": "w-${JOB_COMPLETION_INDEX}",
                  "endpoint": "git@github.com:acme/project.git",
                  "secretEnv": "DISPAT_EXECUTION_SECRET",
                  "concurrency": 1
                },
                "logFormat": "json"
              }
              EOF
              exec dispat choreographer --root /work --state-dir /state --idle-timeout 900
          env:
            - name: DISPAT_EXECUTION_SECRET
              valueFrom:
                secretKeyRef: {name: dispat-execution, key: secret}
          resources:
            requests: {cpu: "7", memory: 24Gi}
            limits: {memory: 24Gi}
          volumeMounts:
            - {name: work, mountPath: /work}
            - {name: state, mountPath: /state}
            - {name: git-ssh, mountPath: /home/worker/.ssh, readOnly: true}
      volumes:
        - name: work
          emptyDir: {}
        - name: state
          emptyDir: {}
        - name: git-ssh
          secret: {secretName: worker-git-key, defaultMode: 0400}
```

Include `dispat`, `git` and the required build tools in the image. The release pipeline applies the Job, then starts
`dispat release` on the orchestrator. Preflight waits for every listed choreographer to answer before dispatching work.
After fifteen idle minutes, the pods exit successfully and the node autoscaler can remove unused machines.

The choices in the manifest that matter:

| Setting | Why |
|---------|-----|
| `completions` equal to the number of listed choreographers | Every listed choreographer has to answer the preflight. A pool of another size needs another choreographer list. |
| `concurrency: 1` and a CPU request close to a whole machine | A build usually takes every core it finds. One slot per pod, one pod per machine, is what makes a pending pod mean a new machine. |
| `safe-to-evict: "false"` | The cluster autoscaler does not drain a machine from under a running task. |
| `terminationGracePeriodSeconds` as long as `timeouts.task` | On `SIGTERM` a choreographer finishes what it claimed. A shorter grace period kills the task with it. |
| `backoffLimit: 0`, `restartPolicy: Never` | A choreographer that failed is looked at, not restarted into the middle of a run. |
| `nodeSelector` on the architecture | It has to agree with the packages' `buildPlatforms`. Run one Job per platform when a release needs several. |

A StatefulSet with a volume claim per pod is the variation for large repositories. Its pods are named by ordinal in the
same way, they keep their fetched objects between releases, and the pipeline scales it up before a release and back to
zero after one. Use `--idle-timeout 0` there, because a StatefulSet restarts a container that exits.

## Secrets and isolation

A choreographer pod runs the commands an assignment carries, and an assignment is accepted when it verifies under the signing
secret. Whoever holds that secret, and can write to the repository the messages travel through, runs commands in
these pods. Read
[what distributed execution exposes](../distributed-execution.md#security-what-distributed-execution-exposes-and-how-to-contain-it)
for the exposures that are not specific to a cluster, the trust-zone rule for the secret, and the operator checklist.
What a cluster adds to that:

- Give the choreographers a namespace of their own, no service account token, a non-root user, and a NetworkPolicy that
  allows egress to the Git host, the orchestrator's HTTPS return endpoint and the registries the builds read.
- Keep the signing secret and the choreographer Git key in Secrets that only this namespace mounts, and do not mount the
  release job's credentials anywhere in it. The Git key reads the sources and creates the choreographer's
  `dispat-pending-*`, `dispat-output-*` and `dispat-failed-*` branches; the host's ref rules keep it away from
  canonical coordination and release refs.
- A pool sharing one secret is one trust zone. Two namespaces that should not be able to run each other's commands
  need two secrets.
- Keep publishing credentials off the choreographers. The publish stage always runs on the orchestrator, with or without a
  space login. Use `runOnly: [choreographer, orchestrator]` to keep eligible build work on choreographers.

## Admission and retries {#what-dispat-does-not-do}

Each choreographer in this example must answer preflight. A required choreographer that fails preflight causes
`E225`. To add capacity during a different run, preauthorize the choreographer with `lateJoin: true` and pin its
identity. It must pass signed admission before claiming work.

The example uses the default one-attempt policy. A lost pod can fail its package. A retry in the same run depends on
the signed attempt policy, including whether the command may be repeated after uncertain contact loss. Each pod
writes its configuration file to set its choreographer name.
