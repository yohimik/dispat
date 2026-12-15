# Changelog

## contracts/sonic/v0.1.0-rc.0 (2026-12-15)

### Features

- add GitHub-first builds and sponsored worker rewards ([3593717](https://github.com/yohimik/dispat/commit/3593717c015fbb7bce851c2242a0a1c2e53820f7)) (by yohimik)
  Pin GitHub worker priority and optional exclusive publication per run while
  preserving existing execution modes and orchestrator result verification.

  Pool native-token sponsorship for open-source command tasks. Pay the final
  accepted external executor, refund contributors after GitHub success or
  finished unsuccessful work, and preserve escrow during unknown outcomes.

  Validate GitHub policy, retry and refund accounting, replay protection, and
  withdrawal failures and reentrancy. All 160 Solidity tests and two launcher
  tests pass, together with formatting, build, and the local ledger demo.

- add Sonic CCME planning, ledger and execution package ([c219881](https://github.com/yohimik/dispat/commit/c21988137fba5365dfa72c420bfa7d7e1cd745c5)) (by yohimik)

### Authors

- yohimik
