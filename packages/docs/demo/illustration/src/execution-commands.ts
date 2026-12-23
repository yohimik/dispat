// The transcript can load the examples without importing the Remotion scenes.
export const releaseCommands = ['compilation', 'hybrid', 'interpretation'].map(
  (mode) => `dispat release --distribution-mode=${mode}`,
);
export const verifyCommand = 'dispat run verify --network testnet';
