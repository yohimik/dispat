# npm and Docker in one graph

This is the polyglot monorepo release dispat exists for. You have a TypeScript library, a service that uses it, and a
Docker image that ships the service. Each space brings its own scripts and its own ordering rule, and the dependency
edges connect them into one graph.

```json
{
  "scripts": {
    "npm-build": "npm ci && npm run build",
    "npm-publish": "npm publish --access public",
    "img-build": "docker build --build-arg SERVICE_VERSION=\"$DISPAT_WORKSPACE_SERVICE_VERSION\" -t registry.example.com/$DISPAT_PACKAGE:$DISPAT_NEW_VERSION .",
    "img-publish": "docker push registry.example.com/$DISPAT_PACKAGE:$DISPAT_NEW_VERSION",
    "npm-lock": "npm install --package-lock-only"
  },
  "spaces": {
    "libs": {
      "path": "packages",
      "flow": {
        "build": "npm-build",
        "publish": "npm-publish"
      },
      "autoVersion": {
        "enabled": true,
        "syncLock": [
          "npm-lock"
        ]
      },
      "isBuildWaitingPublish": true
    },
    "images": {
      "path": "images",
      "flow": {
        "build": "img-build",
        "publish": "img-publish"
      }
    }
  },
  "dependencies": {
    "service": [
      "sdk"
    ],
    "service-image": [
      {
        "provider": "service",
        "keep": true
      }
    ]
  }
}
```

Put `sdk` and `service` under `packages/` with their own `package.json` and `package-lock.json` files.
The service imports the published SDK and declares it in `package.json`. Both packages inherit
`isBuildWaitingPublish: true` from `libs`. The service waits for the SDK upload to finish before rewriting
its dependency range, refreshing its lockfile and running `npm ci`.

Put the Dockerfile under `images/service-image`. Have it accept the `SERVICE_VERSION` build argument and
use it to install the exact service version. For example, in a Node-based image:

```dockerfile
ARG SERVICE_VERSION
RUN test -n "$SERVICE_VERSION" && npm install --global "@acme/service@$SERVICE_VERSION"
```

The image waits for the service upload because the service is its provider and inherits the publish gate.
The kept edge declares an input fetched by the Dockerfile. A `feat(sdk)^^: ...` commit requests releases for all
three. The npm packages must be visible to the npm clients used by the build and lock scripts.

If you use an npm workspace where the service builds against the local SDK, set
`isBuildWaitingPublish: false` on `sdk` and use the workspace's shared-lockfile commands. Keep the publish
gate on `service` for the image build. See
[build boundaries](./release-integration.md#choose-the-build-boundary).
