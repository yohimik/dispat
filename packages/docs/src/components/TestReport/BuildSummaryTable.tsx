import type {FC} from 'react';
import type {BuildSummaryRow} from '@site/plugins/test-report/build';
import styles from './styles.module.css';

export interface BaseBuildSummaryTableProps {
  rows: BuildSummaryRow[];
}

export interface BuildSummaryTableProps extends BaseBuildSummaryTableProps {
  children?: never;
}

/** One row per tool, mode and profile: completed trials of all trials, and every figure's median, range and count. */
export const BuildSummaryTable: FC<BuildSummaryTableProps> = (props) => {
  const {rows} = props;
  return (
    <div className={styles.scroll}>
      <table>
        <thead>
          <tr>
            <th>Tool</th><th>Mode</th><th>Profile</th><th>Completed / trials</th>
            <th>Elapsed, median [min–max]</th><th>Executors ready</th><th>First task start</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id}>
              <td><code>{row.tool}</code></td><td>{row.mode}</td><td>{row.profile}</td>
              <td className={styles.number}>{row.trials}</td><td className={styles.number}>{row.elapsed}</td>
              <td className={styles.number}>{row.executorsReady}</td><td className={styles.number}>{row.firstTaskStart}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};
