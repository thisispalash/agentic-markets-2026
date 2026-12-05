# Ardorinator 3000 — First Plan

On approval, save this document to `ai/plans/first-plan.md`. Do not start contracts, the web app, or deploys in that step. Implementation starts only when asked.

**Product:** Ardorinator 3000 (the docs still say MEMBERNET 3000 and Loyalty Layer)
**Event:** ETHGlobal Agentic Markets
**Status:** plan of record, nothing built yet
**Date:** 2026-12-05

---

## Sources

Read, in the order they should win when they disagree:

1. `../loyalty-layer-overview.html` — product shape. Drop-in loyalty for a brand. Points expire and burns make the remainder scarcer. Web3 stays invisible. Optional Uniswap v4 permissioned market.
2. `../membernet-3000-brief.md` and `../membernet-3000.html` — sprint scope and prize targets. Same product as the loyalty-layer page, plus Bloxchain as the brand admin.
3. `../agentic-loyalty-overview.html` — earlier direction. x402 middleware, Hedera HTS, and a closed pay-with-points loop. Kept as background. This plan does not follow it.

Repo today:

- `ai/plans/` is empty. This file is the first plan.
- `contracts/ardorware/` is empty. Loyalty code lands here.
- `contracts/khaalinames/` is a fresh Foundry Counter starter. It is not the archived khaaliNames repo. Leave it alone in this plan.
- `web/` is empty.

The archived khaaliNames and rootcamp-capstone repos are not in this tree. Do not block the loyalty demo on importing them.

---

## Product

A brand can stand up a loyalty program and issue expiring rewards without seeing wallets, gas, or tokens. A guest earns points on a purchase, sees a balance and a countdown, and redeems them. Unused points burn when the window ends, so the remaining supply gets smaller. The brand can later allow a restricted secondary market. Until they do, points stay inside the program.

The Hunger Inc story (Bombay Canteen and the other rooms) is a demo narrative. One sample program is enough. No multi-brand catalog.

Prize shape this plan is aimed at:

- Uniswap: a v4 permissioned pool, sequenced after the ledger works.
- ParticleCS / Bloxchain: the brand admin is a governed account. The demo shows one allowed action and one rejected action on-chain. Video target is 2–4 minutes, on an officially supported network, using current `@bloxchain/contracts` and `@bloxchain/sdk`.

---

## Scope

### In this plan

- A loyalty registry: create a program, earn, redeem, expire-and-burn, supply cap.
- Members keyed by the brand's own guest id. No end-user wallet.
- Brand admin as a Bloxchain governed account, with an allowed earn and a rejected earn.
- A small brand console: create, issue, balance with countdown, redeem, and the allowed/rejected result.
- A permissioned Uniswap v4 pool after the loop above is real.
- A written demo run-of-show.

### Out

- Hedera, HTS, HCS.
- x402, `toll-gate`, and paying an API with points.
- Agents, and the ENS agent prize.
- Product catalog, checkout, Shopify, or POS webhooks. The console issues points by hand.
- Milestone names, dictionaries, ENSv2 registries, deprecation utilities.
- Renaming the parent HTML files. The product name in new writing is Ardorinator 3000.
- A rules engine. The sprint earn action is "brand issues N points for one event."
- Recycling burned points back into the cap.

---

## Decisions

**Lots, with a cap that does not refill.** A plain balance cannot expire per grant. Each earn is a lot: member, amount remaining, `expiresAt`. Live balance is the sum of that member's lots that have not expired and still have remaining points. Redeem spends the soonest-expiring lots first. Expiry and redeem both destroy points. `mintedTotal` only goes up. Burns do not make room under the cap. Scarcity is "fewer points exist." A price only appears if the brand turns a pool on.

**Lazy burn, plus a public settle.** Reads report live balances without a transaction. `settle` writes the burn so outstanding supply actually drops. Earn and redeem settle that member first. Anyone can settle a batch, so the demo can show the supply number fall.

**One registry, programs as ids.** All programs live in one contract. The owner of a program id is the only caller who can earn, redeem, or change settings for it. One Bloxchain account owns the demo program. Separate per-brand deployments can wait.

**Non-transferable ledger.** The registry has no transfer. The brand app moves points by earning and redeeming. A market, later, uses a separate ERC-20 wrapper minted 1:1 only for allowlisted holders, backed by lots locked in the registry. Uniswap's Permissioned Pools hook then enforces the allowlist. The pool never becomes the source of truth for expiry.

**Clock in seconds.** The contract stores an expiry duration in seconds. The console offers 30, 60, and 90 day presets, plus a 120 second demo preset so a recording can show a burn. Tests warp time. Sepolia cannot warp, so the burn beat is recorded against local Anvil. The allowed/rejected beat is recorded on a Bloxchain-supported testnet (Sepolia, unless the official deployment list says otherwise at build time).

**Identity is a guest id.** `bytes32` derived from the brand's id (phone, Shopify id, guest number). The console shows the guest id, the balance, and the next expiry. Addresses and tx hashes stay behind a "show chain" control used for the prize video.

**Governed admin, three outcomes.** The program owner is the Bloxchain account.

- Earn at or under the per-call cap, from the allowlisted operator: executes.
- Earn over the cap, or from any other caller: rejected on-chain. Balance unchanged.
- Changing the cap or the expiry window: proposed and held for review. It does not apply in the same transaction.

The token contract stays ours. Bloxchain governs who may call it. That matches their asset-issuance guide: mint authority sits on the smart account, policy allowlists the contract and the function.

**Market uses the official permissioned-pool path.** Allowlist checker plus the Uniswap permissions adapter and hook. No custom hook unless that path cannot pause swaps or split swap permission from LP permission. It can do both. "Only the brand redemption path may sell" is an allowlist of the brand and the redemption operator.

**Test the ledger first.** Foundry tests for cap, FIFO redeem, expiry, and rejected callers exist before the console. The console is a thin client of the same contract.

---

## Shape

```mermaid
flowchart TD
  console["Brand console"] --> registry["Loyalty registry"]
  registry --> lots["Lots: earn, FIFO redeem, expiry burn"]
  governed["Bloxchain governed account"] --> registry
  registry --> wrapper["ERC-20 wrapper, only if market is on"]
  wrapper --> pool["Uniswap v4 permissioned pool"]
```

Create program, then earn, then either redeem or wait and settle:

```mermaid
sequenceDiagram
  participant Brand
  participant Account as Governed account
  participant Registry
  Brand->>Account: issue 500 to guest-1042
  Account->>Registry: earn
  Registry-->>Brand: lot, balance 500, countdown
  Brand->>Account: issue far over the cap
  Account-->>Brand: rejected, balance unchanged
  Brand->>Registry: redeem 200
  Registry-->>Brand: balance 300, oldest lots first
```

---

## Work, in order

Each unit is something a later session can pick up on its own. Stop after U3 and the product story already runs locally. U4 is the Bloxchain prize. U6 is the Uniswap prize.

### U1. Foundry project in `contracts/ardorware`

**Goal.** A Foundry project that builds and runs an empty test suite.

**Files.** `contracts/ardorware/` (`foundry.toml`, `src/`, `test/`, `script/`). Do not touch `contracts/khaalinames/`.

**Approach.** New project in the empty `ardorware` folder. Solidity version matched to what the Bloxchain contracts and Uniswap v4 expect once those deps are added. No application logic in this unit.

**Test expectation.** `forge test` passes with no product tests yet.

### U2. Registry, lots, cap, redeem, burn

**Goal.** One brand program can issue points, redeem them, and burn them on expiry. The cap does not refill.

**Depends on.** U1.

**Files.**

- `contracts/ardorware/src/LoyaltyRegistry.sol`
- `contracts/ardorware/test/LoyaltyRegistry.t.sol`

**Approach.** Program fields: owner, display name, symbol, cap, expiry duration, `mintedTotal`. Lot fields: program id, member id, remaining, `expiresAt`. Owner calls earn and redeem. Views return live balance and live outstanding without writing. `settle` deletes expired remaining and reduces outstanding. Earn and redeem settle that member first. Redeem walks soonest expiry first. No transfer function.

**Test scenarios.**

- Create a program with cap 1_000 and a 90 day window. Earn 500 for member A. Live balance is 500. `mintedTotal` is 500. Outstanding is 500.
- Earn 600 more for A. Reverts. Cap is cumulative minted, and 500 plus 600 crosses it. Balance stays 500.
- Earn 200 for A and 200 for B. Warp past A's first lot only. A's live balance drops by that lot. B is unchanged. Outstanding drops by the expired amount only after `settle`. A second `settle` changes nothing.
- Two lots for A, expiry T1 then T2. Redeem a quantity that splits across them. The T1 lot is consumed before T2. A later warp burns only what T2 still holds.
- Redeem more than the live balance. Reverts. Lots unchanged.
- Earn of zero reverts. Redeem of zero reverts. Unknown program id reverts.
- A caller who is not the program owner cannot earn, redeem, or change the expiry duration.
- After a full expiry and `settle`, `mintedTotal` is unchanged and a new earn that would fit only if burns refilled the cap still reverts.

**Done when.** Those tests pass, and a script can create a program, earn, warp, settle, and print live outstanding.

### U3. Guest ids on the program

**Goal.** The brand identifies a member by their own id. The console never needs an end-user address.

**Depends on.** U2.

**Files.** Extend `LoyaltyRegistry.sol` and `LoyaltyRegistry.t.sol`.

**Approach.** Member id is `bytes32`. The registry does not validate what the preimage was. The console hashes a guest number or email and stores the display string off-chain for the demo. On-chain, only the hash matters. Add a view that returns a member's lots in expiry order so the console can show the next countdown.

**Test scenarios.**

- Two different guest strings that hash differently do not share a balance.
- The same hash across two program ids does not share a balance.
- The next-expiry view returns the soonest live lot and ignores already-spent and already-expired lots.

**Done when.** A test earns to a hash, reads the countdown, redeems, and sees the next lot.

### U4. Bloxchain brand admin

**Goal.** The demo program is owned by a governed account. One earn executes. One earn is rejected on-chain. One settings change waits for review.

**Depends on.** U2. U3 should already be in, so the earn target is a guest id.

**Files.**

- `contracts/ardorware/script/GovernedProgram.s.sol` — wire the account as owner, or transfer ownership after create.
- `web/` is not required yet. A cast/script log is enough for this unit.
- Note the official deployment addresses in `ai/plans/first-plan.md` only after they are copied from current Bloxchain docs. Do not hardcode from memory.

**Approach.** Deploy the registry. Deploy or reuse a Bloxchain account on a supported testnet. That account becomes the program owner. Policy allowlists the registry's earn function for an operator role, with a per-call ceiling. Anything else on that contract, including `setExpiry` and `setCap`, requires a proposal and a review wait. The operator key is the only hot key the demo uses.

**Test scenarios.**

- Local tests fake the owner with a plain address and already cover "non-owner reverts" in U2. Do not mock Bloxchain inside Foundry for the prize. The prize evidence is a testnet transaction pair.
- Allowed: operator earns 500 to `guest-1042`. Receipt success. Balance 500.
- Rejected: same operator earns an amount over the policy ceiling. The governed account refuses. Balance stays 500. Keep the failed tx hash.
- Held: a proposal to change the expiry window does not change the stored duration in that same transaction.

**Done when.** The two tx hashes and the unchanged-settings tx are written down for the video.

### U5. Brand console

**Goal.** A person can do the loyalty loop in the browser without reading chain vocabulary.

**Depends on.** U2 and U3. Point it at U4's testnet deployment when that exists. Before that, point it at local Anvil.

**Files.**

- `web/` — one small app. No auth, no catalog.
- A short README in `web/` with the local run steps.

**Approach.** Screens, in one page:

- Create program: name, symbol, cap, expiry preset.
- Issue: guest id, amount. Result is "issued" or "rejected."
- Guest lookup: balance, next expiry countdown, list of lots.
- Redeem: guest id, amount.
- Settle expired, and show outstanding supply before and after.
- "Show chain" reveals addresses and tx hashes. Default copy does not say wallet, gas, token, or mint.

Use the 120 second preset for the recording. Use a 90 day preset for the Hunger Inc walkthrough.

**Test expectation.** No browser automation in this plan. Check the page by hand against Anvil: create, issue, lookup, redeem, warp or wait, settle, and confirm the numbers match `cast` reads.

**Done when.** That click-through matches the contract.

### U6. Permissioned pool

**Goal.** The brand can turn on a restricted market. Allowlisted addresses can swap. Everyone else cannot. The brand can pause swaps.

**Depends on.** U2. U4 is independent, but the video is cleaner if the pool's admin is the same governed account.

**Files.**

- `contracts/ardorware/src/PointsWrapper.sol` — ERC-20 claims on locked lots.
- `contracts/ardorware/src/ProgramAllowlist.sol` — checker the Uniswap adapter calls.
- `contracts/ardorware/test/PointsWrapper.t.sol`
- `contracts/ardorware/test/ProgramAllowlist.t.sol`
- A deploy script that creates the pool through Uniswap's permissioned-pool flow.

**Approach.** Market mode defaults to off. When the owner turns it on, a member's live lots can be locked and the wrapper minted to an allowlisted address. Unlocking burns the wrapper and restores the lots, with the original expiries. Wrapper transfer goes through the token allowlist so a non-allowlisted address cannot hold claims. The pool uses Uniswap's permissions adapter and hook. Swap permission and LP permission are separate flags. Pause stops new swaps. Expiry still burns lots that were not locked. Locked lots keep their expiry. On settle, a locked expired lot burns and the matching wrapper is no longer redeemable for points. Document that edge in the test name so the demo does not lock points it is about to show expiring.

**Test scenarios.**

- Market off: lock reverts. No wrapper supply.
- Allowlisted address locks 100 live points. Wrapper balance is 100. Registry live balance for that member drops by 100. Unlock restores the same lot expiry.
- A non-allowlisted address cannot receive wrapper tokens.
- `checkAllowlist` returns swap-allowed for an allowlisted swapper and denies a random address. LP permission is a separate yes.
- Pause: swap check returns deny for an address that was previously allowed. Unlock still works so points are not trapped.
- Cap is unchanged by lock and unlock. Lock is not a mint against the cap.

**Done when.** On a testnet, an allowlisted swap succeeds and a second wallet's swap reverts, with both hashes saved. If this unit slips, the loyalty loop and the Bloxchain pair still ship. Say so in the video rather than faking a pool.

### U7. Demo run-of-show

**Goal.** A two to four minute recording script that shows the product and the two prize beats.

**Depends on.** U5. U4 for the rejection. U6 only for the optional market beat.

**Files.** `ai/plans/demo-run-of-show.md` when someone writes it. Not part of saving this plan.

**Beats.**

1. Create "Canteen Stars," cap one billion, 90 day preset. Mention the demo will use a two minute window so expiry fits on camera.
2. Issue 500 to guest 1042. Show balance and countdown. No chain words.
3. Issue an amount over the policy cap. Show rejected. Open "show chain" on the failed tx.
4. Redeem 200. Balance 300.
5. Wait out the short window, or settle on Anvil after a warp. Outstanding supply drops. Say that unused stars burned and the cap did not refill.
6. If U6 landed: allowlisted desk swaps, stranger is rejected, brand pauses the pool.

---

## Assumptions

- The brief wins over the agentic overview. Hedera and x402 stay out unless you say otherwise.
- Sepolia is the testnet, pending a check of Bloxchain's current official deployment list during U4.
- One sample brand is the whole demo.
- End users do not hold keys in this sprint. The brand app acts for a guest id.
- Official Uniswap permissioned-pool contracts are used as deployed. We write the allowlist checker and the wrapper, not a new hook.
- `contracts/khaalinames` stays a placeholder. Basic "identity issuance" in the brief is satisfied here by the guest id. Name generation is a later plan.

---

## Risks

- **Bloxchain policy rejects the wrong call.** The allowed and rejected earns must differ by the policy, not by a bug in our contract. Rehearse both txs before recording.
- **Expiry is invisible on Sepolia.** Do not promise a live testnet burn inside a four minute take. Record that beat on Anvil.
- **Wrapper versus lots.** Locking points into a pool and also expiring them will confuse the demo. The script expires unlocked points only.
- **Permissioned-pool deploy is a long integration.** U6 is last on purpose. The product story does not depend on it.
- **Archived naming code.** Pulling khaaliNames in now would spend the sprint on unfinished modules. A later plan can do that.

---

## Done looks like

`ai/plans/first-plan.md` exists and matches this document. The tree is otherwise unchanged.
