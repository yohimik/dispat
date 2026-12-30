import React from 'react';
import {fleetConfigs} from './generated';

const rows = {
  small: 'Small fleet. libkdegames builds on the orchestrator and K Mines and KFourInLine consume its artifacts.',
  large: 'Large fleet. KTextEditor builds on the orchestrator and Kate and KDevelop consume its artifacts.',
};

export default function KDEFleetConfigs(): React.ReactElement {
  return (
    <>
      {fleetConfigs.map(({id, files}) => (
        <section key={id}>
          <p>{rows[id as keyof typeof rows]}</p>
          {files.map(({name, project, text}) => (
            <figure key={name}>
              <figcaption><code>{project}/dispat.json</code></figcaption>
              <pre style={{whiteSpace: 'pre-wrap', overflowWrap: 'anywhere'}}><code>{text}</code></pre>
            </figure>
          ))}
        </section>
      ))}
    </>
  );
}
