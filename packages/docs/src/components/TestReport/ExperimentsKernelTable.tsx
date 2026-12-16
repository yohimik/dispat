import type {FC} from 'react';
import {kernelRows} from '@site/plugins/test-report/kernel';
import {buildSummaryRows} from '@site/plugins/test-report/build';
import {BuildSummaryTable} from './BuildSummaryTable';
import {useExperimentCells} from './index';
import {KernelTable} from './KernelTable';

export interface BaseExperimentsKernelTableProps {}
export interface ExperimentsKernelTableProps extends BaseExperimentsKernelTableProps { children?: never }

const NO_ROWS_COUNT = 0;

export const ExperimentsKernelTable: FC<ExperimentsKernelTableProps> = (props) => {
  const {} = props;
  const cells = useExperimentCells();
  const rows = kernelRows({cells});
  if (rows.length === NO_ROWS_COUNT) return <p>No Linux kernel build campaign has been recorded for this version.</p>;
  const summary = buildSummaryRows({entries: cells.flatMap((cell) => cell.linuxKernel === undefined ? [] : [{tool: cell.tool, result: cell.linuxKernel}])});
  return (
    <>
      <BuildSummaryTable rows={summary} />
      <KernelTable rows={rows} />
    </>
  );
};
