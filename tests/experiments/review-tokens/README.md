# Release review input tokens

The [release experiments page](../../../packages/docs/docs/internals/experiments.mdx#release-review-input-tokens)
describes the scenario, exclusions, and totals. The inputs come from the side-by-side release comparison. Each
fixture has its original file bytes, with a `.txt` extension so it is read as text. The counter encodes each
file independently and never executes its contents.

From the repository root, install the pinned tokenizer in a temporary directory and run the counter:

```sh
tokenizer_dir=$(mktemp -d)
npm install --prefix "$tokenizer_dir" --no-save --no-package-lock js-tiktoken@1.0.21
node tests/experiments/review-tokens/count.mjs "$tokenizer_dir/node_modules/js-tiktoken"
```

With the tokenizer installed, counting runs locally and makes no model calls.
