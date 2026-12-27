// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

import Link from '@docusaurus/Link';
import type {FC} from 'react';

import styles from './styles.module.css';

export interface BaseDispatTheoremProps {}

export interface DispatTheoremProps extends BaseDispatTheoremProps {
  children?: never;
}

const FORMULA_TEX = String.raw`T=\min_{\pi\in\Pi}\int_{\Omega_\pi}C_\pi(\omega)\,\mathrm{d}P_\pi(\omega)`;
const DIFFERENTIAL_SPACING = '0.1667em';
const TWO_MACHINE_SCHEDULING_SOURCE = 'https://perso.ens-lyon.fr/loris.marchal/scheduling/ptas.pdf#page=10';

export const DispatTheorem: FC<DispatTheoremProps> = (props) => {
  const {} = props;

  return (
    <>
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
      <p className={styles.notation}>
        <i>Π</i> contains feasible strategies, <i>Ω</i><sub>π</sub> their possible runs,{' '}
        <i>C</i><sub>π</sub> their finish times and <i>P</i><sub>π</sub> their probabilities.
        The formula defines the objective and leaves open whether dispat attains it.
      </p>
      <ul className={styles.facts}>
        <li>Graham's list scheduling on <i>s</i> identical slots with fixed task durations and zero overhead finishes within <i>2 − 1/s</i> times the optimum.</li>
        <li>
          Minimizing makespan for independent, nonpreemptive jobs on two identical machines is{' '}
          <Link className={styles.citation} to={TWO_MACHINE_SCHEDULING_SOURCE}
            aria-label="NP-hard (Schuurman and Woeginger, section 0.3.1)">NP-hard</Link>.
        </li>
      </ul>
    </>
  );
};
