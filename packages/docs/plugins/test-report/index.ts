import fs from 'node:fs/promises';
import path from 'node:path';

import logger from '@docusaurus/logger';
import type {LoadContext, Plugin} from '@docusaurus/types';

import {experimentReleases} from './experiment-release';
import {TEST_REPORT_PLUGIN} from './name';
import type {ReportData} from './types';
import {validateArchivedReport, validateReport} from './validate';

/**
 * Where the release run puts the report before building the site. It is
 * gitignored: the numbers describe a test run, not a revision, so they are
 * measured into place by the docs package's own report stage (see
 * packages/docs/dispat.yaml) rather than committed or carried by CI.
 */
const REPORT = path.join('data', 'report.json');
const ARCHIVES = path.join('static', 'test-reports');
const VERSIONS = 'versions.json';

/**
 * Set for the release build, and only there. A site built locally or by the CI
 * build gate has no report and says so on the page; a site about to be
 * published must not, so the one build whose output people read is the one
 * that refuses to start without it.
 */
const REQUIRE = 'DISPAT_DOCS_REQUIRE_REPORT';
const ARCHIVE_VERSION = 'DISPAT_DOCS_REPORT_VERSION';

interface ReadVersionsOptions {
  siteDir: string;
}

/** The released doc snapshots versions.json names; none in a new checkout. */
async function readVersions(options: ReadVersionsOptions): Promise<string[]> {
  const {siteDir} = options;
  try {
    const parsed = JSON.parse(await fs.readFile(path.resolve(siteDir, VERSIONS), 'utf8')) as unknown;
    if (Array.isArray(parsed) && parsed.every((version) => typeof version === 'string')) return parsed;
  } catch {
    // A new checkout can have no released doc snapshots yet.
  }
  return [];
}

interface ReadArchiveFilesOptions {
  archivesPath: string;
}

/** The archived reports' file names, sorted; none when the folder is absent. */
async function readArchiveFiles(options: ReadArchiveFilesOptions): Promise<string[]> {
  const {archivesPath} = options;
  try {
    return (await fs.readdir(archivesPath)).filter((file) => file.endsWith('.json')).sort();
  } catch (cause) {
    if ((cause as NodeJS.ErrnoException).code !== 'ENOENT') throw cause;
    return [];
  }
}

interface ReadReportSourceOptions {
  reportPath: string;
  required: boolean;
}

/**
 * The measured report's text, or null when a build that does not require it
 * has none. A release build without it fails here.
 */
async function readReportSource(options: ReadReportSourceOptions): Promise<string | null> {
  const {reportPath, required} = options;
  try {
    return await fs.readFile(reportPath, 'utf8');
  } catch (cause) {
    if (required) {
      logger.error`A release build needs path=${REPORT}, which could not be read. It is built by ${'go run github.com/yohimik/dispat/tools/testreport build'} from a full test run and downloaded by the release workflow.`;
      throw cause;
    }
    logger.warn`No path=${REPORT} in this build: the coverage, test-results, benchmarks and experiments pages will render without numbers. This is expected outside a release.`;
    return null;
  }
}

/**
 * Feeds the coverage, test-results, benchmarks and experiments pages from the
 * report a release run measured, so no statement about the test suite, no
 * performance figure and no experiment's verdict is written by hand.
 */
export default function testReport(context: LoadContext): Plugin {
  const reportPath = path.resolve(context.siteDir, REPORT);
  const archivesPath = path.resolve(context.siteDir, ARCHIVES);
  const required = process.env[REQUIRE] === '1';
  return {
    name: TEST_REPORT_PLUGIN,

    getPathsToWatch: () => [reportPath, archivesPath, path.resolve(context.siteDir, 'data', 'experiments-release.json')],

    async loadContent(): Promise<ReportData> {
      const versions = await readVersions({siteDir: context.siteDir});
      const archiveVersion = process.env[ARCHIVE_VERSION] ?? '';
      if (archiveVersion && !required) throw new Error(`${ARCHIVE_VERSION} is only valid for a required release build`);
      if (archiveVersion && !versions.includes(archiveVersion)) {
        throw new Error(`${ARCHIVE_VERSION}=${archiveVersion} is not present in ${VERSIONS}`);
      }
      // A stable release explicitly names the snapshot its report belongs to.
      // Without that stamp, the report belongs only to /next/: even the newest
      // frozen docs must read their own archive rather than borrow local data.
      const currentVersions = ['current', ...(archiveVersion ? [archiveVersion] : [])];
      const archiveFiles = await readArchiveFiles({archivesPath});
      const archivedVersions: string[] = [];
      for (const file of archiveFiles) {
        const version = file.slice(0, -'.json'.length);
        const archive = JSON.parse(await fs.readFile(path.join(archivesPath, file), 'utf8')) as unknown;
        validateArchivedReport(archive, version);
        archivedVersions.push(version);
      }
      const releases = await experimentReleases(context.siteDir, archiveVersion);
      const source = await readReportSource({reportPath, required});
      if (source === null) return {report: null, currentVersions, archivedVersions, experimentReleases: releases};
      const report = validateReport(JSON.parse(source));
      if (required && process.env.GITHUB_SHA && report.commit !== process.env.GITHUB_SHA) {
        throw new Error(`Report commit ${report.commit} does not match GITHUB_SHA ${process.env.GITHUB_SHA}`);
      }
      if (archiveVersion) {
        await fs.mkdir(archivesPath, {recursive: true});
        const destination = path.join(archivesPath, `${archiveVersion}.json`);
        const temporary = `${destination}.${process.pid}.tmp`;
        try {
          await fs.writeFile(temporary, `${JSON.stringify({docsVersion: archiveVersion, report}, null, 2)}\n`);
          await fs.rename(temporary, destination);
        } finally {
          await fs.rm(temporary, {force: true});
        }
        if (!archivedVersions.includes(archiveVersion)) archivedVersions.push(archiveVersion);
      }
      logger.info`Test report: ${report.coverage.total.percent.toFixed(1)}% of ${String(
        report.coverage.total.statements,
      )} statements, ${String(report.suite.totals.tests)} tests, ${String(
        report.experiments.cells.length,
      )} experiment cells, measured at commit ${report.commit.slice(0, 12)}.`;
      return {report, currentVersions, archivedVersions, experimentReleases: releases};
    },

    contentLoaded({content, actions}) {
      // `content` is typed as unknown because Docusaurus's plugin type is
      // invariant in it; loadContent above is what pins the shape.
      actions.setGlobalData(content as ReportData);
    },
  };
}
