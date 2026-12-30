import {useDocsVersion} from '@docusaurus/plugin-content-docs/client';
import {usePluginData} from '@docusaurus/useGlobalData';
import {kdeFleetDifferences, kdeRows} from '@site/plugins/test-report/kde';
import {TEST_REPORT_PLUGIN} from '@site/plugins/test-report/name';
import type {ReportData} from '@site/plugins/test-report/types';
import React from 'react';

const labels = {
  'kde-serial': 'Serial dependants, adjusted',
  'kde-parallel': 'Parallel dependants',
  'dispat-fleet': 'dispat compilation fleet',
};

function seconds(ms: number): string {
  return `${(ms / 1000).toFixed(3)} s`;
}

function cleanSpread(median: number, range: {min: number; max: number}): string {
  return `${seconds(median)} (${seconds(range.min)}–${seconds(range.max)})`;
}

function bytes(value: number): string {
  return `${value.toLocaleString('en-US')} B`;
}

function difference(ms: number, baseline?: string): string {
  if (ms === 0) return baseline ? `the same wall time as ${baseline}` : 'the same wall time';
  const elapsed = `${seconds(Math.abs(ms))} ${ms < 0 ? 'less' : 'more'} wall time`;
  return baseline ? `${elapsed} than ${baseline}` : elapsed;
}

export function ExperimentsKDE(): React.ReactElement {
  const {experimentReleases} = usePluginData(TEST_REPORT_PLUGIN) as ReportData;
  const release = experimentReleases[useDocsVersion().version];
  const publication = release?.kde;
  if (!release || !publication) return <p>No verified KDE measurements are available for this docs version.</p>;
  const {record, sha256} = publication;
  const smallOnly = record.schema === 'dispat-kde-experiment/v2';
  const cleanHeading = smallOnly ? 'Clean median (range)' : 'Clean median';
  return (
    <>
      <p>
        Experiments package <code>{release.version}</code> includes the KDE campaign measured from{' '}
        <time dateTime={record.startedAt}>{record.startedAt}</time> to{' '}
        <time dateTime={record.endedAt}>{record.endedAt}</time>.
        {' '}Placement: <strong>{record.placement}</strong>.
      </p>
      {smallOnly && <p>No large row was measured.</p>}
      {kdeRows(record).map((row) => {
        const gaps = kdeFleetDifferences(row.arms);
        return (
          <section key={row.id}>
            <h3>{row.provider} → {row.dependants.join(' and ')} ({row.id})</h3>
            {smallOnly && (
              <p>
                The elapsed clock starts with the attempt and ends when the last dependant finishes its build-and-test
                script. Both serial rows use the same attempts. The adjusted row subtracts the gap between the first
                dependant finishing its build-and-test script and the second starting its own. Each clean row summarizes
                five runs. Each warm value comes from one run.
              </p>
            )}
            <table>
              {smallOnly && <caption>Build-and-test elapsed time</caption>}
              <thead><tr><th scope="col">Schedule</th><th scope="col">{cleanHeading}</th><th scope="col">Warm trial</th></tr></thead>
              <tbody>
                {row.arms.map((arm) => (
                  <tr key={arm.arm}>
                    <th scope="row">{labels[arm.arm]}</th>
                    <td>{smallOnly ? cleanSpread(arm.wall.clean, arm.cleanRanges.wall) :
                      `${seconds(arm.wall.clean)} (${arm.cleanCount} runs)`}</td>
                    <td>{seconds(arm.wall.warm)}</td>
                  </tr>
                ))}
                {row.arms.filter((arm) => arm.arm === 'kde-serial').map((arm) => (
                  <tr key="raw-serial">
                    <th scope="row">Serial dependants, raw clock</th>
                    <td>{smallOnly ? cleanSpread(arm.rawWall.clean, arm.cleanRanges.rawWall) :
                      seconds(arm.rawWall.clean)}</td>
                    <td>{seconds(arm.rawWall.warm)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {smallOnly ? (
              <>
                <p>
                  On the build-and-test clock, the fleet took {difference(gaps.parallel.clean, "KDE's parallel schedule")}
                  {' '}at the clean median and {difference(gaps.parallel.warm, "KDE's parallel schedule")} in the warm trial. The clean ranges
                  describe the observed runs. One warm trial per schedule gives no estimate of warm-run variability.
                </p>
                <p>
                  The full attempt envelope runs from the same start through the remaining checks and cleanup.
                  The serial envelope includes the gap between the dependent builds.
                </p>
                <table>
                  <caption>Full attempt envelope</caption>
                  <thead><tr><th scope="col">Schedule</th><th scope="col">{cleanHeading}</th><th scope="col">Warm trial</th></tr></thead>
                  <tbody>
                    {row.arms.map((arm) => (
                      <tr key={arm.arm}>
                        <th scope="row">{arm.arm === 'kde-serial' ? 'Serial dependants' : labels[arm.arm]}</th>
                        <td>{cleanSpread(arm.envelope.clean, arm.cleanRanges.envelope)}</td>
                        <td>{seconds(arm.envelope.warm)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <p>
                  Qualification passed the archive integrity and cache isolation checks. Both dependants rejected
                  missing, altered and shadowed provider inputs. Each measured sample passed both dependants' checks
                  that configuration, compilation, linking and runtime used the current library build.
                  Runtime verification used a post-test probe.
                </p>
              </>
            ) : (
              <p>
                Against the adjusted serial schedule, the fleet took {difference(gaps.serial.clean)} at the clean median
                and {difference(gaps.serial.warm)} in the warm trial. Against the parallel schedule, it took{' '}
                {difference(gaps.parallel.clean)} at the clean median and {difference(gaps.parallel.warm)} in the warm trial.
              </p>
            )}
            <details>
            <summary>Break-even against serial dependants</summary>
            <p>
              With full overlap, the second worker covers the added scheduling and transfer cost when the
              shorter serial build exceeds that cost. Compare the actual fleet overlap with the same cost
              to see whether the observed parallel window covered it.
            </p>
            <table>
              <thead><tr><th scope="col">Paired trial</th><th scope="col">Shorter serial build</th>
                <th scope="col">Fleet overlap</th><th scope="col">Planning difference</th>
                <th scope="col">Transfer difference</th><th scope="col">Added cost</th>
                <th scope="col">Adjusted wall difference</th></tr></thead>
              <tbody>
                {row.breakEven.map((pair) => (
                  <tr key={`${pair.cache}-${pair.repetition}`}>
                    <th scope="row">{pair.cache} {pair.repetition}</th>
                    <td>{seconds(pair.serialShorter)}</td>
                    <td>{seconds(pair.overlap)}</td>
                    <td>{seconds(pair.planningDelta)}</td>
                    <td>{seconds(pair.transferDelta)}</td>
                    <td>{seconds(pair.extraCost)}</td>
                    <td>{seconds(pair.wallDelta)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p>
              Trials are paired by cache condition and repetition. Differences subtract serial from fleet.
              Overlap is the intersection of the dependants’ build-through-tests intervals. Added cost is
              the sum of the two measured phase differences. The wall difference uses the adjusted serial clock and includes any other schedule effects. The phase comparison does not
              decompose that wall difference.
            </p>
          </details>
          {row.arms.map((arm) => (
              <details key={arm.arm}>
                <summary>{labels[arm.arm]} measurements and verification</summary>
                <table>
                  <thead><tr><th scope="col">Metric</th><th scope="col">Clean median</th><th scope="col">Warm trial</th></tr></thead>
                  <tbody>
                    {([
                      ...arm.projects.map((job) => [`${job.name} elapsed`, job.elapsed, seconds] as const),
                      ['Full process envelope', arm.envelope, seconds],
                      ['Planning and coordination', arm.planning, seconds],
                      ['Transfer and verification', arm.verification, seconds],
                      ['Total job-envelope CPU time', arm.cpu, seconds],
                      ['Largest job peak RSS', arm.rss, bytes],
                      ['Peak disk', arm.disk, bytes],
                      ['Logical provider artifact', arm.logical, bytes],
                      ['Bytes transferred to both dependants', arm.transport, bytes],
                    ] as const).map(([label, measured, format]) => (
                      <tr key={label}>
                        <th scope="row">{label}</th>
                        <td>{format(measured.clean)}</td>
                        <td>{format(measured.warm)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <p>
                  {arm.witnessCount} passed dependant witnesses across the accepted runs.
                  {' '}{arm.probeCount} used a separate post-test runtime probe.
                  {' '}{arm.allowedFailures} job results were recorded as allowed test failures.
                </p>
              </details>
            ))}
          </section>
        );
      })}
      <details>
        <summary>Record identities</summary>
        <ul>
          <li>Harness commit <code>{record.harnessCommit}</code></li>
          <li>dispat commit <code>{record.dispatCommit}</code></li>
          <li>Input lock SHA-256 <code>{record.inputsSha256}</code></li>
          <li>Measurement record SHA-256 <code>{sha256}</code></li>
        </ul>
      </details>
    </>
  );
}
