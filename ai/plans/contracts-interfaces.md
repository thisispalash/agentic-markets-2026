# Contract interfaces

Implement these as new source. The ethonline tree and [khaaliNamesV1](https://github.com/khaaliDimaag/khaaliNamesV1) are references for behavior. Do not `forge install` them, and do not import their files.

| Write | Path |
| --- | --- |
| Names, dictionaries, factory, forwarding resolver | `contracts/names/` |
| Splitter, pot, points token, hook | `contracts/rewards/` |

ENSv2, Uniswap v4, and Bloxchain stay external. Call them. Do not copy their source into this repo.

Do not port `khaaliSimpleAccountV0`, `Ikhaali4337`, or `Ikhaali7579`. A customer and a provider are Bloxchain `BasicAccount`s. The only account work in this repo is the allowlist in the last section.

`contracts.md` is the map and the deploy story. This file is the surface to code. Amounts below are the units the functions take.

- USDC amounts are atomic units, 6 decimals. `1_000_000` is one USDC.
- Points in the pot are whole points, not 18-decimal units.
- The points ERC-20 uses 18 decimals. The pot multiplies by `1e18` when it mints or burns the token.
- `pointsPerUsdc` is whole points minted per `1_000_000` atomic USDC deposited. The opening value is `100`.

Do not implement `khaaliDeprecationV1`. No version struct, no `deprecate`, no `abandon`, no `migrate`. Dictionaries and the generator are immutable after deploy. A replacement is a new deployment. The factory is then pointed at the new generator.

---

## Dictionaries

One deployment per word list. The word bytes live in an SSTORE2 blob. The dictionary contract holds the pointer, the count, the stride, and the name.

Reference checks, keep them: `wordLength` and `wordCount` are non-zero, the name is non-empty, the blob is a contract, and `blob.code.length == wordCount * wordLength + 10` (the extra 10 is the SSTORE2 prefix). No admin. The reference `migrate` function is the post-deprecation read. Drop it.

```solidity
interface IkhaaliDictionaryV2 {
    error DictionaryNeedsName();
    error WordLengthMustNotBeZero();
    error DictionaryMustNotBeEmpty();
    error DictionaryMustNotBeZeroAddress();
    error DictionaryLocationBlobSizeInvalid(uint256 expected, uint256 received);
    error DictionaryIndexOutOfBounds(address dictionary, uint256 length, uint256 index);

    function getDictionaryName() external view returns (string memory);
    function wordCount() external view returns (uint64);
    function wordLength() external view returns (uint32);
    function wordAt(uint256 index) external view returns (string memory);
}
```

Deploy three lists for the first milestone set: colors, adjectives, animals. The lists are deploy arguments, not constants inside the dictionary contract.

---

## Name generator

One deployment. It returns strings. It does not register names and it does not store owners.

`useDefault` in the reference calls `_setupDefault`, which reverts `Unimplemented`. Do not ship that path. The constructor takes the dictionaries, the milestone table, and the bitmask explicitly. A deploy script may pass the V1 sizes. The contract does not hardcode them.

At most 16 dictionaries and 15 milestones. Milestone `0` (`JUST_DEPLOYED`) is not a real milestone. `maxMilestone` is the highest configured one, and `sizes.length` equals that value.

The bitmask has 16 bits per milestone, one bit per dictionary, low bits first. Bits above `16 * maxMilestone` are stored as zero. A milestone whose selected dictionaries cannot produce `sizes[i]` distinct names reverts. Sizes must be strictly increasing.

`getDeterministicName(recipient, milestone)` is pure in its inputs: same pair, same string, for the life of this dictionary set.

```solidity
enum Milestone {
    JUST_DEPLOYED, // 0, not a usable milestone
    MILESTONE_1,
    MILESTONE_2,
    MILESTONE_3,
    MILESTONE_4,
    MILESTONE_5,
    MILESTONE_6,
    MILESTONE_7,
    MILESTONE_8,
    MILESTONE_9,
    MILESTONE_A,
    MILESTONE_B,
    MILESTONE_C,
    MILESTONE_D,
    MILESTONE_E,
    MILESTONE_F
}

interface IkhaaliNamesV2 {
    error DictionaryListEmpty();
    error TooManyDictionaries();
    error DictionaryMustBeUnique();
    error UnsupportedDictionaryInterface(address dictionary);
    error MilestoneTooHigh();
    error TooManyMilestones();
    error MilestoneMismatch();
    error MilestoneCannotBeZero();
    error MaxMilestoneCannotBeZero();
    error MilestoneMaskCannotBeZero();
    error FutureMilestoneMustBeGreater();
    error MilestoneNotAchievable(Milestone m, uint80 expected, uint80 possible);

    function nameToDict(bytes12 nameHashLsb) external view returns (address);
    function maxMilestone() external view returns (Milestone);
    function bitmask() external view returns (uint256);

    /// @return milestoneNumber 1-based position in the enum.
    /// @return milestoneCount How many distinct names this milestone claims.
    /// @return mask The 16 dictionary bits for this milestone.
    function getMilestoneDetails(Milestone m)
        external
        view
        returns (uint8 milestoneNumber, uint80 milestoneCount, uint16 mask);

    function getDeterministicName(address recipient, Milestone m) external view returns (string memory);
    function getTimestampedName(address recipient, Milestone m) external view returns (string memory);
    function getSeededName(address recipient, Milestone m, uint256 salt) external view returns (string memory);
}
```

`nameToDict` keys the last 12 bytes of `keccak256(dictionaryName)`, matching the reference. Two dictionaries with the same name revert. Generation reads `wordAt`. There is no admin and no pause.

---

## Factory

One deployment. The only contract that assembles a tree. It holds no USDC and no points.

It calls ENSv2 `IStandardRegistry.register` on the parent registry. Do not reimplement the registry. `register(label, owner, subregistry, resolver, roleBitmap, expiry)` is the upstream signature. The factory picks the label, the owner, and which resolver.

Labels it creates:

| Call | Name |
| --- | --- |
| `registerApp` | `<label>.khaali.eth` |
| `registerUser` | `<label>.kdio.eth` |
| inside `registerApp` | `src.<app>.khaali.eth`, `x402.<app>.khaali.eth` |
| `joinApp` | `<user>.<app>.khaali.eth` and `<app>.apps.<user>.kdio.eth` |

`registerApp` and `registerUser` ask `IkhaaliNamesV2.getDeterministicName` when `customLabel` is empty. A non-empty custom label is the alias drawn on the map. It is a second label owned by the same account, not a second account.

Expiry passed to ENS should be long. Name expiry is not reward expiry. Do not reuse the pot's expiry window here.

```solidity
interface IkhaaliNSFactoryV1 {
    error EmptyLabel();
    error AppUnknown(bytes32 appId);
    error UserUnknown(bytes32 userId);
    error AlreadyJoined(bytes32 appId, bytes32 userId);

    event AppRegistered(bytes32 indexed appId, string label, address providerAccount, address appRegistry);
    event UserRegistered(bytes32 indexed userId, string label, address userAccount);
    event Joined(bytes32 indexed appId, bytes32 indexed userId, address forwardingResolver);
    event NamesUpdated(address indexed previous, address indexed next);

    function names() external view returns (address);

    /// @dev Protocol account, delayed path. New registrations use `next`.
    ///      Names already issued do not change.
    function setNames(address next) external;

    /// @param providerAccount Bloxchain account that will own the app tree.
    /// @param customLabel Empty means generate. Otherwise this exact label.
    /// @return appId keccak256 of the canonical label.
    function registerApp(address providerAccount, string calldata customLabel, Milestone milestone)
        external
        returns (bytes32 appId);

    /// @param userAccount Bloxchain account. The user resolver's addr() must return this.
    function registerUser(address userAccount, string calldata customLabel, Milestone milestone)
        external
        returns (bytes32 userId);

    /// @dev Writes both member names and one forwarding resolver.
    function joinApp(bytes32 appId, bytes32 userId) external;

    /// @dev Contract-resolver record for pot, splitter, points, or hook.
    ///      `kind` is "pot", "splitter", "points", or "hook".
    function publishContract(bytes32 appId, string calldata kind, address deployed) external;
}
```

`registerApp`, `registerUser`, and `joinApp` are callable by the protocol account's registrar role. `publishContract` is callable by that app's provider account. The factory is not the owner of the published pot.

---

## Resolvers

Stock ENSv2 `PermissionedResolver` stores `addr` and `text`. Use it for the app resolver, the user resolver, and the contract resolver. Do not wrap those in a new contract unless a record cannot be expressed as `addr` or `text`.

Text keys:

| Name | Key | Value |
| --- | --- | --- |
| Contract kind | `khaali.kind` | `pot`, `splitter`, `points`, `hook`, `generator`, `factory` |
| App account | `khaali.account` | provider Bloxchain account, checksummed hex |
| Pot | `khaali.pot` | pot address |
| Chain | `khaali.chain` | CAIP-2 id, `eip155:84532` for the first deploy |
| Endpoint URL | `khaali.url` | toll-gate URL for one slug |
| Endpoint slug | `khaali.slug` | the label under `x402.<app>` |
| USDC | `khaali.usdc` | USDC contract |
| Splitter | `khaali.splitter` | splitter address |

Do not write `khaali.price`, `khaali.rebate`, or `khaali.rate`. Those come from the 402 response and from `IPot.quote`.

### Forwarding resolver

One deployment per membership, or one deployment that stores a pair of node ids. Both names return the same `addr` and the same text. A write through either name updates the shared record. The user's Bloxchain account is the only writer.

```solidity
interface IForwardingResolver {
    error NodeNotPaired(bytes32 node);
    error AlreadyPaired(bytes32 left, bytes32 right);

    /// @dev Bind the app-side member name and the user-side app name.
    ///      Called by the factory during joinApp.
    function pair(bytes32 appSideNode, bytes32 userSideNode) external;

    function peer(bytes32 node) external view returns (bytes32);
}
```

`addr` and `text` follow the ENSv2 resolver selectors so a normal ENS client resolves either name. Implement those selectors. Reads look up the pair and return the shared record.

### Endpoint directory

The wildcard on `x402.<app>.khaali.eth` reads this. Adding a route here does not require a new ENS transaction. The resolver's offchain gateway (or a direct eth_call, for the demo) calls `endpoint`.

```solidity
struct Endpoint {
    string slug;
    string url;
    address splitter;
    address pot;
    address usdc;
    uint64 chainId;
}

interface IEndpointDirectory {
    error SlugEmpty();
    error EndpointUnknown(bytes32 appId, string slug);

    event EndpointSet(bytes32 indexed appId, string slug, string url);

    /// @dev Provider account only. Price is intentionally absent.
    function setEndpoint(bytes32 appId, Endpoint calldata endpoint) external;

    function endpoint(bytes32 appId, string calldata slug) external view returns (Endpoint memory);
}
```

---

## Splitter

`payTo` for the provider's 402 responses. USDC is transferred here by the facilitator before `account` is called. The clerk (toll-gate) then attributes the received amount.

`fee + rebate` must equal `usdcAmount`, and `usdcAmount` must be covered by the USDC balance that is not yet attributed. A second call with the same `paymentId` reverts. Attributed rebate is pulled into the pot in this transaction. Attributed fee stays in the splitter until the provider account withdraws it.

The splitter does not mint points and does not know `pointsPerUsdc`.

```solidity
interface ISplitter {
    error PaymentAlreadyAccounted(bytes32 paymentId);
    error AmountsDoNotSum(uint256 fee, uint256 rebate, uint256 usdcAmount);
    error InsufficientUnattributed(uint256 have, uint256 need);
    error NotClerk(address caller);
    error NotProvider(address caller);

    event Accounted(bytes32 indexed paymentId, address indexed payer, uint256 fee, uint256 rebate);
    event FeeWithdrawn(address indexed to, uint256 amount);

    function usdc() external view returns (address);
    function pot() external view returns (address);
    function provider() external view returns (address);
    function clerk() external view returns (address);
    function feeBalance() external view returns (uint256);

    /// @dev Clerk only. Transfers `rebate` USDC to the pot and credits `fee` to the provider.
    ///      Does not call pot.mint. The clerk does that next, with the same paymentId.
    function account(bytes32 paymentId, address payer, uint256 usdcAmount, uint256 fee, uint256 rebate) external;

    /// @dev Provider account only. Withdraws attributed fees. Cannot withdraw rebate USDC.
    function withdrawFees(address to, uint256 amount) external;

    /// @dev Provider account, delayed path. Replaces the toll-gate clerk.
    function setClerk(address next) external;
}
```

---

## Pot

The ledger. One per provider. Lots are the balances. The ERC-20 is a mirror updated in the same transaction.

`mint` is clerk-only. It requires `ISplitter` to have attributed `rebateUsdc` to this `paymentId` (read that from the splitter, or have `account` return and check an event the pot verifies against splitter storage). Minted points are `rebateUsdc * pointsPerUsdc / 1_000_000`. Minting `usdcAmount * pointsPerUsdc / 1_000_000` (the full payment, fee included) is a bug. A mint that would make total points claim more USDC than the pot holds reverts.

`burn` spends soonest-expiring live lots first. It reduces the USDC liability by `points * usdcHeld / pointsAlive` before the burn, using the pre-burn totals, and it does not transfer that USDC out. The same `paymentId` cannot burn twice. `paymentId` for a burn is the toll-gate request id, not the cash payment id.

`settleExpired` deletes dead remaining and leaves USDC. Anyone may call it. `sweep` sends leftover USDC to `provider` only when `pointsAlive()` is zero.

`quote` is a view. It settles nothing. It returns the points required to cover `usdcValue` at the live rate. When `pointsAlive` is zero and `usdcHeld` is zero, the quote for a new program uses `pointsPerUsdc` (100 points per USDC). When `pointsAlive` is zero and `usdcHeld` is not, `quote` reverts. The caller should `sweep` first.

```solidity
struct Lot {
    address payer;
    uint256 remaining; // whole points
    uint64 expiresAt;
}

interface IPot {
    error NotClerk(address caller);
    error NotProvider(address caller);
    error PaymentAlreadyMinted(bytes32 paymentId);
    error PaymentAlreadyBurned(bytes32 paymentId);
    error RebateNotAttributed(bytes32 paymentId);
    error MintExceedsBacking(uint256 points, uint256 usdcHeld);
    error InsufficientLivePoints(address payer, uint256 have, uint256 need);
    error SweepWhilePointsAlive(uint256 pointsAlive);
    error ZeroAmount();

    event Minted(bytes32 indexed paymentId, address indexed payer, uint256 points, uint64 expiresAt);
    event Burned(bytes32 indexed paymentId, address indexed payer, uint256 points, uint256 usdcLiability);
    event Expired(address indexed payer, uint256 points);
    event Swept(address indexed provider, uint256 usdc);

    function usdc() external view returns (address);
    function pointsToken() external view returns (address);
    function splitter() external view returns (address);
    function provider() external view returns (address);
    function pointsPerUsdc() external view returns (uint256);
    function expirySeconds() external view returns (uint64);
    function usdcHeld() external view returns (uint256);
    function pointsAlive() external view returns (uint256);
    function livePoints(address payer) external view returns (uint256);

    /// @dev Whole points a payer must burn to cover `usdcValue` atomic USDC.
    ///      Rounds up so the pot is never underpaid.
    function quote(uint256 usdcValue) external view returns (uint256 points);

    function mint(bytes32 paymentId, address payer, uint256 rebateUsdc) external;

    function burn(bytes32 paymentId, address payer, uint256 points) external;

    function settleExpired(address payer) external;

    function sweep() external;

    /// @dev Provider account, delayed path.
    function setPointsPerUsdc(uint256 next) external;

    /// @dev Provider account, delayed path. Applies to lots minted after the change.
    function setExpirySeconds(uint64 next) external;
}
```

Changing `pointsPerUsdc` does not rewrite old lots. The live rate is always `usdcHeld / pointsAlive`, not the stored peg. The stored peg is only the mint size for the next cash rebate, and the quote used before the first deposit.

---

## Points token

ERC-20. Decimals 18. The pot is the only minter and the only burner.

Transfers between ordinary accounts revert. Transfers to `poolManager` and `hook` succeed only while `resaleOpen` is true. The hook and the pool manager may transfer back to the pot, which burns. A points payment on an endpoint does not transfer this token to the provider. The pot burns it.

If this balance and the pot's live points disagree, stop and repair from the pot. Do not let the hook invent the difference.

```solidity
interface IPointsToken {
    error NotPot(address caller);
    error TransferClosed(address from, address to);
    error ResaleClosed();

    function pot() external view returns (address);
    function hook() external view returns (address);
    function poolManager() external view returns (address);
    function resaleOpen() external view returns (bool);

    /// @dev Pot only. `amount` is 18-decimal token units (whole points times 1e18).
    function mint(address to, uint256 amount) external;

    /// @dev Pot only.
    function burn(address from, uint256 amount) external;

    /// @dev Provider account, delayed path. Also sets hook and poolManager the first time.
    function setResale(bool open, address hook, address poolManager) external;
}
```

---

## Reward hook

One hook on one pool. Inherit the Uniswap v4 hook base and enable `beforeSwap`, `beforeSwapReturnDelta`, and `beforeAddLiquidity`. No other callbacks.

The pool is off until the provider opens resale. Redeeming points for an API call does not go through this hook. That path is `IPot.burn`.

This hook is for an agent selling points to another agent. It must not pay USDC from the pot. Resale USDC is a balance the provider deposited into the hook.

`sender` on `beforeSwap` is the caller of `PoolManager.swap`. That caller must be the customer's Bloxchain account. Do not allowlist a router. Do not read `tx.origin`. A broadcaster submits the outer transaction, so `tx.origin` is the relayer.

Reject liquidity whose price range sits below `IPot.quote` for one USDC, and reject a swap that would clear below that rate. Reject `beforeAddLiquidity` from anyone except the provider account.

Do not write the pot rate into `slot0`.

```solidity
interface IRewardHook {
    error ResaleClosed();
    error SwapperNotCustomer(address sender);
    error BelowPotRate(uint256 pointsOut, uint256 maxPoints);
    error NotProvider(address caller);
    error PaysFromPot();

    event ResaleDeposit(address indexed from, uint256 usdc);
    event ResaleWithdraw(address indexed to, uint256 usdc);

    function pot() external view returns (address);
    function points() external view returns (address);
    function provider() external view returns (address);

    /// @dev True if `account` is a customer Bloxchain account allowed to swap.
    ///      The factory or the provider account maintains this set.
    function isCustomer(address account) external view returns (bool);

    function setCustomer(address account, bool allowed) external;

    /// @dev Provider account. Moves USDC into the hook. This is not pot USDC.
    function depositResale(uint256 usdcAmount) external;

    /// @dev Provider account, delayed path.
    function withdrawResale(address to, uint256 usdcAmount) external;
}
```

A swap the hook accepts burns the sold points through the pot only if those points are leaving circulation. If the buyer is another customer, the points move and the lots must move with them: the pot needs a `transferLots(from, to, points)` called by the hook, soonest-expiring first, and the token moves in the same transaction. Do not leave the lots with the seller after the token balance has moved. Add that function to the pot when the hook is built. It is not on the cash or endpoint-burn path.

```solidity
interface IPotResale {
    /// @dev Hook only, and only while resale is open.
    ///      Moves soonest-expiring live lots. Does not change usdcHeld or pointsAlive.
    function transferLots(address from, address to, uint256 points) external;
}
```

---

## Bloxchain allowlist

No Solidity account. After `BasicFactory.cloneBlox`, the SDK allowlists these calls. One-signature means the owner signs and the broadcaster submits, with no time lock. Delayed means the account time lock runs.

Customer account, one-signature:

- `IPot.burn` where `payer` is this account.
- `IPointsToken` transfer to the hook, only after resale is open.
- `IRewardHook` is not called by the customer except as `PoolManager.swap`'s sender.
- ENS writes on `apps.<user>.kdio.eth`.

Customer account, never:

- `IPot.mint`, `ISplitter.account`, `ISplitter.withdrawFees`, `IRewardHook.depositResale`, `IRewardHook.withdrawResale`, `setPointsPerUsdc`, `setExpirySeconds`, `setClerk`.

Provider account, one-signature, clerk role:

- `ISplitter.account`.
- `IPot.mint`.

Provider account, one-signature, endpoint-admin role:

- `IEndpointDirectory.setEndpoint`.
- Nothing on the pot.

Provider account, delayed, owner:

- `ISplitter.withdrawFees`, `ISplitter.setClerk`.
- `IPot.setPointsPerUsdc`, `IPot.setExpirySeconds`.
- `IPointsToken.setResale`.
- `IRewardHook.depositResale`, `IRewardHook.withdrawResale`.
- Pointing the factory at a new name generator.

A mint from a caller who is not the clerk, and a clerk mint larger than the attributed rebate, must both revert. That pair is the allowed-versus-rejected demo.

---

## Build order

1. One dictionary, with tests for the blob-length check and for `wordAt`. No deprecation, no `migrate`.
2. `IkhaaliNamesV2` against three dictionaries. Deterministic names are stable. Milestone `0` reverts. A milestone that claims more names than the selected dictionaries can produce reverts.
3. Factory against a local ENSv2 registry. `registerUser` then `joinApp` makes both member names resolve to the same account through `IForwardingResolver`.
4. Splitter and pot on a local USDC. A 1 USDC payment with a 0.10 rebate mints 10 points, not 100. Expiring those 10 leaves the USDC. A second holder's quote improves. Burning the quote leaves the rate unchanged.
5. Points token mirror. After mint, the 18-decimal balance is `points * 1e18`. A plain transfer reverts.
6. Hook last, and only after the pot tests pass. Resale USDC is a different balance from `IPot.usdcHeld`.
