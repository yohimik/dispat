// Shared by the terminal scenes and their copyable transcripts.
export const localRelease = 'dispat --polyrepo=false release';
export const controlCommands = [
  'git -C libs/sdk/src fetch origin && git -C libs/sdk/src checkout origin/main',
  'git commit -am "feat(sdk)^: new tokenizer"',
  'dispat status',
  'dispat',
];
export const linkCommands = ['dispat compute --topology star', 'dispat compute --topology star --write'];
export const fleetCommands = ['dispat status', 'dispat release'];
