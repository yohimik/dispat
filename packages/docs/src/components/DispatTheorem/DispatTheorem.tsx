// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import Link from '@docusaurus/Link';
import type {FC} from 'react';

import styles from './styles.module.css';

export interface BaseDispatTheoremProps {
  className?: string;
}

export interface DispatTheoremProps extends BaseDispatTheoremProps {
  children?: never;
}

const MODEL_URL = 'https://github.com/yohimik/dispat/blob/main/specs/ccme-spec/SPEC.md#1311-complexity-and-scale';
const FORMULA_TEX = String.raw`T=\min_{\pi\in\Pi}\int_{\Omega_\pi}C_\pi(\omega)\,\mathrm{d}P_\pi(\omega)`;
const DIFFERENTIAL_SPACING = '0.1667em';
const EMPTY_CLASS_NAME = '';

export const DispatTheorem: FC<DispatTheoremProps> = (props) => {
  const {className = EMPTY_CLASS_NAME} = props;

  return (
    <figure className={`${styles.theorem} ${className}`} aria-labelledby="dispat-theorem-title">
      <div className={styles.header}>
        <span className={styles.sectionNumber}>THE DISPAT OBJECTIVE</span>
        <span>§ 13.11</span>
      </div>
      <div className={styles.statement}>
        <span className={styles.label} id="dispat-theorem-title">Minimum expected modeled finish time</span>
        <math className={styles.formula} display="block" aria-label="T equals the minimum over strategies pi in capital Pi of the integral over the execution histories capital Omega sub pi of the completion time C sub pi of omega with respect to the probability measure P sub pi">
          <semantics>
            <mrow>
              <mi>T</mi>
              <mo>=</mo>
              <munder>
                <mo>min</mo>
                <mrow><mi>π</mi><mo>∈</mo><mi>Π</mi></mrow>
              </munder>
              <msub>
                <mo>∫</mo>
                <msub><mi>Ω</mi><mi>π</mi></msub>
              </msub>
              {/* Limit stretchy parentheses to the argument, excluding the integral and its limits. */}
              <msub><mi>C</mi><mi>π</mi></msub>
              <mrow><mo>(</mo><mi>ω</mi><mo>)</mo></mrow>
              <mspace width={DIFFERENTIAL_SPACING} />
              <mi mathvariant="normal">d</mi>
              <msub><mi>P</mi><mi>π</mi></msub>
              <mrow><mo>(</mo><mi>ω</mi><mo>)</mo></mrow>
            </mrow>
            <annotation encoding="application/x-tex">{FORMULA_TEX}</annotation>
          </semantics>
        </math>
        <p className={styles.translation}>Choose the feasible execution strategy with the lowest expected completion time.</p>
        <p className={styles.notation}><i>Π</i> is a finite, nonempty set of strategies for the same workload model and resource constraints. <i>Ω</i><sub>π</sub> is the set of complete possible executions of strategy <i>π</i> and <i>ω</i> is one of them; <i>C</i><sub>π</sub>(<i>ω</i>) is its completion time and <i>P</i><sub>π</sub> is the probability measure over those executions.</p>
        <p className={styles.notation}>All work and delays are included. Strategies are chosen before uncertain outcomes, and every strategy's expected completion time is finite. Each integral is a classical expectation over execution histories, so this is a stochastic minimum-completion-time objective, not a quantum path integral. This defines an objective; it does not claim that dispat finds the minimizing strategy.</p>
      </div>
      <Link className={styles.proof} to={MODEL_URL}>Read the scheduling model <span aria-hidden="true">↗</span></Link>
    </figure>
  );
};
