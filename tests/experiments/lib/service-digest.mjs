import {publishedServiceDigest, releaseClient} from '../../../packages/docs/plugins/experiment-records/download.mjs';

try {
  const client = releaseClient(process.env.EXPERIMENTS_RELEASE_API);
  console.log(await publishedServiceDigest(client, process.argv[2]));
} catch (error) {
  console.error(`Cannot resolve dispat-linux-amd64: ${error.message}`);
  process.exitCode = 1;
}
