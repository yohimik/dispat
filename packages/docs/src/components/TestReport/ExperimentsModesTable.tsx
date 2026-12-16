import type {FC} from 'react';
import {modeRows} from '@site/plugins/test-report/modes';
import {useExperimentCells} from './index';
import {ModesTable} from './ModesTable';

export interface BaseExperimentsModesTableProps {}

export interface ExperimentsModesTableProps extends BaseExperimentsModesTableProps {
  children?: never;
}

const NO_ROWS_COUNT = 0;

export const ExperimentsModesTable: FC<ExperimentsModesTableProps> = (props) => {
  const {} = props;
  const rows = modeRows({cells: useExperimentCells()});
  if (rows.length === NO_ROWS_COUNT) {
    return <p>No mode campaign has been recorded for this version.</p>;
  }
  return <ModesTable rows={rows} />;
};
