import type {FC} from 'react';
import {llvmRows} from '@site/plugins/test-report/llvm';
import {buildSummaryRows} from '@site/plugins/test-report/build';
import {BuildSummaryTable} from './BuildSummaryTable';
import {useExperimentCells} from './index';
import {LLVMTable} from './LLVMTable';

export interface BaseExperimentsLLVMTableProps {}

export interface ExperimentsLLVMTableProps extends BaseExperimentsLLVMTableProps {
  children?: never;
}

const NO_ROWS_COUNT = 0;

export const ExperimentsLLVMTable: FC<ExperimentsLLVMTableProps> = (props) => {
  const {} = props;
  const cells = useExperimentCells();
  const rows = llvmRows({cells});
  if (rows.length === NO_ROWS_COUNT) {
    return <p>No LLVM build campaign has been recorded for this version.</p>;
  }
  const summary = buildSummaryRows({entries: cells.flatMap((cell) => cell.llvm === undefined ? [] : [{tool: cell.tool, result: cell.llvm}])});
  return (
    <>
      <BuildSummaryTable rows={summary} />
      <LLVMTable rows={rows} />
    </>
  );
};
