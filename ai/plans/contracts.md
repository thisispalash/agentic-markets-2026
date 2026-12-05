# Contracts brief

**Status:** what to deploy, and what each contract is for. No code in this file.
**Interfaces:** `ai/plans/contracts-interfaces.md`.
**Map:** `ENSmap.excalidraw` in the ethonline khaaliNames repo, and the export reviewed with it.
**Names:** [khaaliNamesV1](https://github.com/khaaliDimaag/khaaliNamesV1) and the ethonline tree are references. Rewrite them as new source under `contracts/names/`. Do not add either repo as a forge library.
**Reward math:** `ai/plans/token-math.html`. **Gate:** `ai/plans/x402-plan.md`.

The name trees and the reward engine are separate. Names say who a provider is, who a customer is, and where their contracts sit. The pot says what a point is worth. Uniswap is a resale rail on top of the pot. Bloxchain is the account that is allowed to act. None of the four replaces the others.

---

## The map

Two names hang off the ENSv2 ETH Registry.

`khaali.eth` is the app side. A provider is an app. Its contracts, tiers, and members live under that app.

`kdio.eth` is the person side. A customer has one name there, and a list of apps they have joined.

A forwarding resolver is the bridge. `<user>.<app>.khaali.eth` and `<app>.apps.<user>.kdio.eth` resolve to the same account.

```
<root>
  ETH Registry                          ENSv2, already deployed
    khaali.eth
      App Registry
        <app>.khaali.eth                provider
          src.<app>.khaali.eth          that provider's contracts
          x402.<app>.khaali.eth         that provider's paid endpoints
          tierN.<app>.khaali.eth        optional
          <user>.<app>.khaali.eth       member, forwards to kdio
      src.khaali.eth                    shared khaaliNames contracts
        khaaliNames.src.khaali.eth
        khaaliNSFactory.src.khaali.eth
    kdio.eth
      User Registry
        <user>.kdio.eth                 the person
          apps.<user>.kdio.eth          apps they have joined
```

Diamonds on the map are ENSv2 permissioned registries. Rounded boxes are names. Dashed diamonds are resolvers. Dashed arrows marked alias are a second label for the same node, not a second record.

`khaali.eth` and `kdio.eth` are registered on the ETH Registry. Everything below them is a registry we deploy and parent to that name. We do not deploy a new ETH Registry.

---

## What already exists

The ethonline checkout and the archived V1 repo are read-only references. An implementing agent copies behavior into new files. It does not `forge install` those repos, and it does not import them.

| Piece | Reference | What we do |
| --- | --- | --- |
| `khaaliNamesV1`, three fixed dictionaries | archived repo, Sepolia `0xa0715EC44766D28ec2Bc8c7e94716A202937d4F2` | Behavior reference for milestones. Not a dependency. |
| `khaaliDictionaryV2`, `khaaliNamesV2` | ethonline `contracts/src` | Rewrite under `contracts/names/`. Keep arbitrary dictionaries and the milestone bitmask. Leave out `khaaliDeprecationV1`. Dictionaries and the generator are immutable after deploy. |
| Name-service registries and resolvers | ethonline `contracts/src/name-service` | Empty interfaces, and two files declare the wrong interface name. Rewrite from this brief and the map. |
| `khaaliNSFactory`, registrars, tier manager | same tree | Empty. The factory is specified in the interfaces file. |
| `khaaliSimpleAccountV0`, 4337, 7579 | ethonline `contracts/src/account` | Do not port. Bloxchain is the account. |
| ENSv2 registry, resolver, ETH Registry | upstream ENSv2 | Forge dependency. Deploy instances. Do not fork the core. |
| Bloxchain `BasicFactory` / `BasicAccount` | `@bloxchain/contracts` | Configure roles from the SDK. Do not copy the account source into this repo. |
| Uniswap v4 `PoolManager` | Uniswap deployment | Forge dependency for the hook base. The hook, pot, splitter, and points token are new source under `contracts/rewards/`. |

---

## 1. Names

### Dictionaries

One deployed dictionary per word list. V2 stores the words in a bytecode blob (SSTORE2): a name, a word length, a count, and `wordAt`. There is no admin and no successor pointer. A new word list is a new dictionary.

Ship three lists to start, the same job as V1: colors, adjectives, animals. The contract no longer has those lists baked in. Each list is its own deployment of `khaaliDictionaryV2`.

A dictionary does not know about ENS or about users.

### khaaliNamesV2

One deployment, at `khaaliNames.src.khaali.eth`.

It takes a recipient address, a milestone, and optional salt, and returns a string. The same recipient and milestone always return the same name from `getDeterministicName`. Timestamp and external salt exist for the cases that need a different string. Up to 15 milestones. A bitmask says which dictionaries apply at each milestone. V1's presets (`blue-bold-fox-3`, and the early-user milestones) are configuration of this contract, not a separate contract.

This contract only generates. It does not register, resolve, or store who owns a name. Registration is the factory's job, and it should call `getDeterministicName` so the label is stable for that account. Replacing the generator means deploying another one and pointing the factory at it. There is no in-place upgrade.

### khaaliNSFactory

One deployment, at `khaaliNSFactory.src.khaali.eth`. This is the contract the empty interface stands in for.

It is the only caller that should assemble a tree:

- Register an app under the `khaali.eth` app registry. Label is either a generated name or a custom alias the provider paid for.
- Deploy that app's subregistry, app resolver, `src.<app>` contract registry, and contract resolver.
- Register `x402.<app>` as the endpoint folder.
- Register a user under the `kdio.eth` user registry, using a generated label, and point the resolver at that user's Bloxchain account.
- When a user joins an app, register both `<user>.<app>.khaali.eth` and `<app>.apps.<user>.kdio.eth`, and point both at the forwarding resolver.

The factory holds no balances and no reward state.

### Registries

Each diamond is an ENSv2 permissioned registry. We deploy instances and set the parent. We do not write a new registry engine.

| Registry | Parent name | Holds |
| --- | --- | --- |
| App Registry | `khaali.eth` | one subname per provider |
| User Registry | `kdio.eth` | one subname per person |
| Contracts Registry | `src.khaali.eth` | the shared generator and factory |
| App subregistry | `<app>.khaali.eth` | `src`, `x402`, `tierN`, and member labels |
| App contract registry | `src.<app>.khaali.eth` | pot, splitter, hook, toll-gate, points token |
| App tier registry | `tierN.<app>.khaali.eth` | members of that tier. Optional. Not required for the pot. |
| User app registry | `apps.<user>.kdio.eth` | one label per app the person has joined |

Roles on these registries come from ENSv2's permissioned roles. The admin role is the relevant Bloxchain account: the protocol account for `khaali.eth` and `kdio.eth`, the provider account for that app's tree, the user account for `apps.<user>.kdio.eth`.

### Resolvers

Each resolver is an ENSv2 permissioned resolver with a fixed set of records. The map's resolver types:

| Resolver | Used on | Records |
| --- | --- | --- |
| Contract resolver | `*.src.khaali.eth` and `*.src.<app>.khaali.eth` | the contract address, and a text record for what it is (`pot`, `splitter`, `hook`, `generator`) |
| App resolver | `<app>.khaali.eth` | provider display name, provider Bloxchain account, pot address, chain id |
| App-tier resolver | `tierN.<app>.khaali.eth` | tier id. No price. |
| User resolver | `<user>.kdio.eth` | the user's Bloxchain account, the generated label |
| App-user resolver | `<user>.<app>.khaali.eth` | same account, plus the app |
| User-app resolver | `<app>.apps.<user>.kdio.eth` | same account, plus the app |
| Forwarding resolver | the two member names above | both names return the same address and the same text records. Updating one updates what the other reads. |
| Endpoint resolver | `x402.<app>.khaali.eth` and `{slug}.x402.<app>.khaali.eth` | URL, chain, USDC address, splitter, pot. Not the price, not the live rate. |
| Arbitrary resolver | `<name>.<app>.<user>.kdio.eth` | a user-chosen record. Out of the reward path. |

The endpoint resolver is the piece the map does not draw yet. It sits in the app subregistry the same way `src` does. A wildcard on `x402.<app>.khaali.eth` reads the toll-gate config, so a new route does not need its own ENS transaction. The 402 response remains the price if the name and the response disagree.

Custom aliases (`<custom-appname>.khaali.eth`, `<custom-username>.kdio.eth`) are second labels on the same registry node. They are not a second resolver and not a second account.

---

## 2. Bloxchain accounts

We deploy no account implementation. `BasicFactory.cloneBlox` mints a `BasicAccount`. Each account has an owner, a broadcaster, a recovery address, and a time lock of at least one day. A fresh account can receive assets and can do nothing else until roles and allowlists are set.

The khaali simple account, the 4337 interface, and the 7579 interface are not part of this set.

### Customer account

One per person. The address stored on `<user>.kdio.eth`.

| Role | What they may do |
| --- | --- |
| Owner | the person's key. Signs. |
| Broadcaster | a shared relayer. Submits and pays gas. |
| Recovery | the protocol recovery address, distinct from both. |

Allowed calls, on the one-signature path so a payment does not wait a day:

- USDC `transferWithAuthorization` inputs the facilitator already expects, or the equivalent the account can sign.
- Pot `burn` for a points payment, for this account only.
- Points token transfer into the hook, if resale is on.
- ENS updates on `apps.<user>.kdio.eth`.

Not allowed: pot `mint`, splitter `account`, hook admin, anything on another user's account.

### Provider account

One per app. The address stored on `<app>.khaali.eth`. Owner of that app's pot, splitter, hook, and subregistry.

| Role | What they may do |
| --- | --- |
| Owner | signs policy and is the approver for delayed actions. |
| Clerk | the toll-gate operator. One-signature. May call splitter `account` and pot `mint` only for a rebate that the splitter has already accepted. |
| Endpoint admin | one-signature under a ceiling, or delayed if you want a wait. May set a price and a rebate inside bounds the owner set. |
| Broadcaster | submits the clerk's meta-transactions. |
| Recovery | distinct address. |

Delayed path, time lock applies:

- Change `points_per_usdc`, the expiry window, or the rebate ceiling.
- Change the hook's floor rules, or turn the pool on.
- Move the provider fee out of the splitter.
- Replace the clerk.

The allowed-versus-rejected demo is this account: a clerk mint inside the ceiling completes, and a mint above it or from any other caller reverts.

### Protocol account

One account for `khaali.eth`, `kdio.eth`, and the factory. It does not hold pots and it cannot mint points. Creating an app or a user is a one-signature call on the factory from a registrar role, if that role is narrow enough. The generator has no admin. Pointing the factory at a new generator is a delayed action.

---

## 3. Rewards

The rate is pot USDC divided by points still alive. A cash payment splits. Only the rebate enters the pot. Points minted equal `rebate × points_per_usdc`. At the opening peg, `points_per_usdc` is 100, so 0.10 USDC deposited mints 10 points, not 100. Expiry deletes points and leaves the USDC. Spending points deletes both, in proportion, and the rate does not move.

### Splitter

One per provider, named at `splitter.src.<app>.khaali.eth`. This is the `payTo` address in every 402 response for that provider.

USDC arrives here. The clerk calls `account` with the fee amount and the rebate amount. Those two must sum to the USDC just received for that payment. The fee stays withdrawable by the provider account. The rebate is transferred to the pot. A second `account` for the same payment id reverts. The provider account cannot move the rebate after it has been accounted.

The splitter does not know the point rate and does not mint.

### Pot

One per provider, named at `pot.src.<app>.khaali.eth`. Holds the rebate USDC and the lots.

A lot is payer, remaining points, `expiresAt`. `mint` is clerk-only, and only for a rebate the splitter has already moved in. The mint size is `usdc × points_per_usdc`. A mint that would exceed the USDC actually held reverts.

`quote(price)` returns the live points required. `burn(payer, points, paymentId)` spends soonest-expiring live lots first and reduces the liability. It does not send USDC anywhere. The USDC stays so later survivors are backed. The same `paymentId` cannot burn twice.

`settleExpired` drops dead lots and leaves the USDC. Anyone may call it. `sweep` sends the remaining USDC to the provider account only when no live points remain.

The pot is not an AMM and not an ERC-20.

### Points token

One per provider, named at `points.src.<app>.khaali.eth`. ERC-20 so a v4 pool has a currency. The pot remains the ledger.

Balances match live lots. Mint and burn on the token happen only from the pot, in the same transaction as the lot change. Holders cannot transfer to each other. The token may transfer to the pool manager and the hook, and only while resale is on. A points payment on an endpoint burns through the pot. It does not transfer tokens to the provider.

If the token and the pot ever disagree, the pot is the source. A resale swap that cannot pull tokens reverts rather than inventing a second balance.

---

## 4. Uniswap v4

Deployed once per provider, and only if that provider turns resale on. The pool is not the pot. Expired points are not sent to the pool. Sending them there makes the price worse.

| Contract | Who writes it | Job |
| --- | --- | --- |
| `PoolManager`, position manager | Uniswap, already deployed | settlement rail |
| `RewardHook` | us, at `hook.src.<app>.khaali.eth` | the only hook on this pool |
| Points token, pot | us | currencies and the rate |

`RewardHook` uses `beforeSwapReturnDelta`. For a redeem-shaped swap (points in, USDC out) it can take the points, burn them through the pot, and pay USDC from a resale inventory. It must not pay that USDC out of the pot. The pot's USDC is the liability behind holders who have not sold. Resale inventory is a separate deposit the provider chooses to add.

The hook rejects three things.

- A swapper who is not an allowlisted customer account. `sender` is the caller of `PoolManager.swap`. The customer account must be that caller. Allowing a public router allows everyone. `tx.origin` is wrong here because a broadcaster submits the transaction.
- Liquidity below the live pot rate, and any swap that would clear below that rate. Spending points on an endpoint already pays the pot rate with no slippage, so the pool is only useful above it.
- `beforeAddLiquidity` from anyone but the provider account.

The hook does not set `slot0` to the pot rate. Nothing trades through the curve for the rate itself. Quotes that simulate the hook see the hook. The stored pool price does not.

One hook per pool. This hook is the allowlist. It is not stacked on Uniswap's Permissioned Pools hook.

The provider account's delayed path turns the pool on, sets the hook, and moves resale inventory. The clerk cannot.

---

## 5. How a call uses them

1. The agent resolves `weather.x402.<app>.khaali.eth` if it does not already have the URL. It reads the URL, the splitter, and the pot. It ignores any price stored on the name.
2. Toll-gate answers 402 with USDC to the splitter, and with a points amount from `pot.quote`.
3. USDC path. The facilitator settles to the splitter. The clerk account calls `splitter.account`, then `pot.mint`. The route runs.
4. Points path. The customer account calls `pot.burn`. No facilitator, no mint, no splitter. The route runs.
5. Expiry. Anyone calls `pot.settleExpired`. The next quote is better for whoever is still alive. The hook's floor, if the pool is on, reads that new quote.
6. The customer's name does not change. Their Bloxchain account does not change. Only the pot's lots change.

---

## Deploy order

1. Protocol Bloxchain account.
2. Rewritten dictionaries and `khaaliNamesV2` under `contracts/names/`. No deprecation base.
3. `khaali.eth` and `kdio.eth` on the ETH Registry, plus the app registry, user registry, and `src.khaali.eth` contract registry.
4. Factory. Register the generator and the factory under `src.khaali.eth`.
5. For a provider: their Bloxchain account, then the factory builds the app tree, then pot, splitter, and points token, owned by that account.
6. Toll-gate config points at that splitter and pot.
7. Hook and pool only after a redeem and an expiry have been shown against the pot.

---

## Not in this set

- A new ETH Registry, a forked ENSv2 core, or a per-endpoint registry transaction.
- `khaaliNamesV1`, the ethonline tree, or either account stub as a forge library or as imported source.
- `khaaliDeprecationV1`, version pointers, and `migrate`.
- A second account implementation beside Bloxchain.
- A Uniswap position that holds the pot.
- Bloxchain rewritten as an ERC-4337 wallet.
- Tier registries, until a provider has a reason to segment members. The map has a place for them. The pot does not need them.
