import type {FC} from 'react';
import type {ModeRow} from '@site/plugins/test-report/modes';
import styles from './styles.module.css';

export interface BaseModesTableProps {
  rows: ModeRow[];
}

export interface ModesTableProps extends BaseModesTableProps {
  children?: never;
}

/** The mode cells, one row per cell, tool, mode, runner and delivery. */
export const ModesTable: FC<ModesTableProps> = (props) => {
  const {rows} = props;
  return (
    <div className={styles.scroll}>
      <table>
        <thead>
          <tr>
            <th>Cell</th><th>Tool</th><th>Mode</th><th>Each task runs as</th><th>Source and outputs</th><th>Completed / trials</th>
            <th>Window, median [min–max]</th><th>First build start, each repetition</th><th>Executors ready</th><th>Hand-off per hop</th>
            <th>Git processes per task, coordinator / executors</th><th>Refs created</th><th>Plans, coordinator / executors</th>
            <th>Preparation events signed</th><th>Proposals per accepted claim</th>
            <th>Effect command bytes executors receive</th><th>First-node interpreted tasks</th><th>Outcome</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id}>
              <td>{row.cell}</td><td><code>{row.tool}</code></td><td>{row.mode}</td><td>{row.runner}</td><td>{row.delivery}</td>
              <td className={styles.number}>{row.trials}</td><td className={styles.number}>{row.window}</td>
              <td className={styles.number}>{row.firstBuild}</td><td className={styles.number}>{row.executorsReady}</td>
              <td className={styles.number}>{row.hop}</td><td className={styles.number}>{row.gitPerTask}</td>
              <td className={styles.number}>{row.refs}</td><td className={styles.number}>{row.plans}</td>
              <td className={styles.number}>{row.preparations}</td><td className={styles.number}>{row.proposals}</td>
              <td className={styles.number}>{row.effectBytes}</td><td className={styles.number}>{row.interpreted}</td>
              <td>{row.outcome}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
};
