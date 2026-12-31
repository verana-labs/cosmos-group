# Changelog

## v0.54.1

- `EndBlock` work per block no longer grows with finished proposals: tallying
  resumes from a cursor (`0x34`), the policy and group are read only for
  submitted proposals, and tallying and pruning each handle at most
  `keeper.MaxProposalsPerBlock` (1000) proposals per block, the rest waiting
  for the next blocks. No migration: without a cursor the index is gone through
  once from the start.
- A negative voting period is refused when a decision policy is created or
  updated: nobody could vote on its proposals. `SubmitProposal` refuses the
  proposals of a policy already in state with one. Such a policy can still be
  imported from a genesis and corrected.
- `CreateGroupPolicy` claims a base or vesting account with no public key and
  sequence 0 at the derived policy address, keeping its balance (and vesting
  schedule), instead of skipping to the next sequence value, so funding future
  policy addresses no longer makes creation run out of gas.
- A proposal is final once one of its messages has failed in an execution:
  `MsgExec` refuses it, for any executor. An execution refused before any
  message runs (before the minimum execution period, after the maximum one,
  messages not authorized for the policy, no handler) returns `ErrExecRefused`
  and leaves the proposal, its votes and the events as they were. With
  `EXEC_TRY`, such a refusal skips the execution: the vote or the submission
  is recorded and the transaction succeeds.
- A message that executes the proposal it belongs to is refused instead of
  executing the proposal again, level after level, until the gas runs out. A
  proposal is marked (`0x36`) while its messages run; the mark is never
  committed.

## v0.54.0

Imported `x/group` and `proto/cosmos/group` from cosmos-sdk v0.53.8 (Apache-2.0),
including upstream fix GHSA-47ww-ff84-4jrg.

- Import path is `github.com/verana-labs/cosmos-group`; store key, prefixes, proto
  packages, type URLs and amino names are unchanged.
- Built against cosmos-sdk v0.54.4, `github.com/cosmos/cosmos-sdk/store/v2` and
  `cosmossdk.io/log/v2`.
- Added `api/cosmos/group/{v1,module/v1}` (pulsar) since `cosmossdk.io/api` v1
  no longer ships them; `module.proto` `go_package` points there.
- `testutil.GroupModule()` replaces the removed `configurator.GroupModule()`.
- `internal/orm` test support uses the store/v2 multistore API.
- `keeper.assertMetadataLength` uses `errorsmod.Wrap` (vet printf check).
