# Release review input tokens and lines

The [release experiments page](../../../packages/docs/docs/internals/experiments.mdx#release-review-input-tokens)
describes the scenario, exclusions, and totals, and its
[workflow and retry lines](../../../packages/docs/docs/internals/experiments.mdx#release-workflow-and-retry-lines)
section counts the same files by line. The inputs come from the side-by-side release comparison. Each
fixture has its original file bytes, with a `.txt` extension so it is read as text. Both counters read the rows
from `workflows.mjs`, take each file independently, and never execute its contents.

From the repository root, install the pinned tokenizer in a temporary directory and run the token counter:

```sh
tokenizer_dir=$(mktemp -d)
npm install --prefix "$tokenizer_dir" --no-save --no-package-lock js-tiktoken@1.0.21
node tests/experiments/review-tokens/count.mjs "$tokenizer_dir/node_modules/js-tiktoken"
```

With the tokenizer installed, counting runs locally and makes no model calls.

The line counter needs no dependencies. It counts newline-terminated lines and rejects an input without a final
newline:

```sh
node tests/experiments/review-tokens/lines.mjs
```
