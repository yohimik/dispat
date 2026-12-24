// How a release experiment's row names its tool. Turborepo has no version or
// publish command: its row runs the publishing flow its guide documents,
// `turbo run build` and then Changesets' `changeset version` and
// `changeset publish`, so the row says both. The mode and build cells run
// turbo alone and keep the record's own name.
const RELEASE_TOOL_LABELS: Readonly<Record<string, string>> = {turbo: 'turbo + changesets'};

interface ReleaseToolLabelOptions {
  tool: string;
}

/** The tool a release experiment's row names: the record's own name, or the flow it ran. */
export function releaseToolLabel(options: ReleaseToolLabelOptions): string {
  const {tool} = options;
  return RELEASE_TOOL_LABELS[tool] ?? tool;
}
