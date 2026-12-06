# Ardorware reward contracts

> **For agentic workers:** Implement this file task by task. Do not redesign the product. After every green task, commit. Do not push.

**Goal:** Deployable Foundry contracts in `contracts/ardorware` for one provider: a USDC splitter, an expiring points pot, a points ERC-20, and one Uniswap v4 pool whose price cannot clear below the pot.

**Architecture:** Tollgate already calls `splitter.account` then `pot.mint` after a USDC payment, and `pot.quote` for the points price. Those three signatures are frozen. The pot is the rate. The Uniswap v4 pool is a separate resale market. The provider adds real liquidity. The curve runs. The hook reverts when a starting price, a new range, or a swap result is cheaper than the pot. Swaps and liquidity do not move the pot's USDC.

**Tech stack:** Foundry, Solidity `0.8.26`, Cancun, Uniswap v4-core and v4-periphery. No OpenZeppelin. No RPC in tests.

## Global constraints

- Git root is the directory that contains `ai/` and `contracts/`. The Foundry project is `contracts/ardorware/`. Run `forge` from `contracts/ardorware/`. Run `git` from the git root.
- Foundry is already initialized. Do not run `forge init`. Do not create a second project.
- USDC amounts are atomic, 6 decimals. `1_000_000` is one USDC.
- Pot points are whole points. The points ERC-20 has 18 decimals. One whole point is `1e18` token units.
- `pointsPerUsdc` is `100`. A rebate of `100_000` (0.10 USDC) mints `10` points, never `100`.
- `quote` rounds up. Burn liability rounds down: `points * usdcHeld / pointsAlive`, using totals from before the burn.
- Empty pot: `quote(1_000_000) == 100`. If `pointsAlive == 0` and `usdcHeld != 0`, `quote` reverts. Sweep first.
- Commit after each task in this file, once `forge test` is green. One commit per task. Do not amend. Do not commit `out/`, `cache/`, `broadcast/`, or `ai/.DS_Store`.
- Do not edit `tollgate/`, `contracts/khaalinames/`, `contracts/ai-test/`, or `web/`.
- Do not build ENS, khaaliNames, Bloxchain, a facilitator, Hedera, or a brand UI.
- The installed Uniswap source wins on function signatures. Read it before writing the hook. Behavior in this file still wins: do not switch the hook to a delta settlement, a dynamic fee, or a pot-funded pool to make a signature easier.

## Locked product choices

The older notes disagree. This file wins.

| Topic | This build |
| --- | --- |
| Pool | One v4 pool, points against the same USDC the pot uses. Static fee `0`. Tick spacing `60`. |
| Curve | The v4 swap math runs. `beforeSwap` returns a zero delta and a zero fee override. No return-delta flag. |
| Floor | A point must fetch at least as much USDC as the pot currently credits per live point. Equal to the floor is allowed. Below it reverts. |
| Pot USDC | Never transferred by the hook, the pool, or a points payment. |
| Resale inventory | The provider's own points and a separate USDC balance, deposited as a normal v4 position. |
| Expiry | Burns points and leaves USDC, which raises the floor. Expired points are not sent to the pool. |
| Pool inventory expiry | `settleExpired(poolManager)` reverts. Burning the pool manager's token balance would break v4's reserves. Lots can sit in the pool until they are swapped or removed. |
| Who may swap | `sender` on the hook callback, the address that called `PoolManager.swap`. It must be on the customer allowlist. Do not allowlist a shared router. Do not read `tx.origin`. |
| Who may add or remove liquidity | The provider address only. |
| `slot0` | Initialized once, by the provider, to a legal price. The hook never writes the pot rate into `slot0` after that. |

`ai/plans/contracts-interfaces.md` describes an earlier hook that enables `beforeSwapReturnDelta` and holds resale USDC on the hook. Do not implement that. `ai/plans/no-ens.md` describes a hook that skips the curve. Do not implement that. The overview's dynamic-fee hook is not this build. The floor is a revert.

`depositResale` and `withdrawResale` do not exist. There is no hook-held USDC balance.

## Tollgate ABI

`tollgate/internal/chain/abi.go` packs these calls. Do not rename them or reorder arguments.

```solidity
function account(bytes32 paymentId, address payer, uint256 usdcAmount, uint256 fee, uint256 rebate) external;
function mint(bytes32 paymentId, address payer, uint256 rebateUsdc) external;
function quote(uint256 usdcValue) external view returns (uint256 points);
event Burned(bytes32 indexed paymentId, address indexed payer, uint256 points, uint256 usdcLiability);
```

The Burned topic is `keccak256("Burned(bytes32,address,uint256,uint256)")`, which is `0x3187123ab5e689048d13e73f57109981a73f794e6be438986401ebfd9e940f9a`. A test asserts that constant.

`paymentId` is `bytes32`. Tollgate sets a cash id to `keccak256(abi.encode(payer, settlementTxHash))`. The contracts only care that the same id cannot be accounted, minted, or burned twice.

## Files

```
contracts/ardorware/
  foundry.toml
  .gitignore
  README.md
  src/TestUSDC.sol
  src/Splitter.sol
  src/PointsToken.sol
  src/Pot.sol
  src/Floor.sol
  src/RewardHook.sol
  script/Deploy.s.sol
  test/HookMiner.sol
  test/PoolActor.sol
  test/Vectors.t.sol
  test/Floor.t.sol
  test/RewardHook.t.sol
```

Delete `src/Counter.sol`, `test/Counter.t.sol`, and `script/Counter.s.sol` in Task 1.

## Shared vectors

Each vector is its own test. Build the state inside that test.

1. Empty pot. `quote(1_000_000) == 100`.
2. One cash payment, price `1_000_000`, rebate `100_000`, fee `900_000`. Splitter `feeBalance == 900_000`. Pot `usdcHeld == 100_000`. Payer live points `10`. Token balance `10 * 1e18`. Provider can withdraw `900_000` and cannot withdraw the rebate.
3. Ten mints of rebate `1_000_000` each (fee `0` is fine). Pot USDC `10_000_000`. Points alive `1000`. `quote(1_000_000) == 100`.
4. A state with `10_000_000` USDC and `1000` points, of which `50` are in a lot that is already expired. After `settleExpired`, USDC is still `10_000_000`, points alive are `950`, `quote(1_000_000) == 95`.
5. From that state, burn `95` points. Liability removed `1_000_000`. USDC `9_000_000`. Points alive `855`. `quote(1_000_000) == 95`.
6. Mint one more rebate of `1_000_000` (100 points). USDC `10_000_000`. Points alive `955`. `quote(1_000_000) == 96`.
7. Burn the same `paymentId` twice. The second call reverts. The first burn stays burned.
8. Rebate `100_000` mints `10` points. It does not mint `100`.
9. `sweep` while any points are alive reverts. After every lot is expired, `sweep` sends `usdcHeld` to `provider` and leaves `0`. A second sweep transfers `0`.

Also required, outside the nine:

- A non-clerk `account` or `mint` reverts.
- `fee + rebate != usdcAmount` reverts.
- A second `account` for the same id reverts.
- `mint` reverts when `attributedRebate(paymentId)` is not the rebate argument.
- `burn` spends the soonest-expiring live lot first.
- A points burn does not transfer USDC.
- `setPointsPerUsdc` does not rewrite old lots.

---

### Task 1: Toolchain and test USDC

**Files:**
- Modify: `contracts/ardorware/foundry.toml`
- Create: `contracts/ardorware/.gitignore`
- Create: `contracts/ardorware/src/TestUSDC.sol`
- Create: `contracts/ardorware/test/Vectors.t.sol`
- Delete: `contracts/ardorware/src/Counter.sol`, `test/Counter.t.sol`, `script/Counter.s.sol`

**Interfaces:**
- Produces: `TestUSDC.mint(address,uint256)`, 6 decimals, unrestricted ERC-20.

- [ ] **Step 1: Replace `foundry.toml`**

```toml
[profile.default]
src = "src"
out = "out"
libs = ["lib"]
solc = "0.8.26"
evm_version = "cancun"
optimizer = true
optimizer_runs = 200
via_ir = true
remappings = [
    "forge-std/=lib/forge-std/src/",
    "@uniswap/v4-core/=lib/v4-core/",
    "@uniswap/v4-periphery/=lib/v4-periphery/",
]
```

Write `.gitignore`:

```
cache/
out/
broadcast/
```

- [ ] **Step 2: Install Uniswap**

From `contracts/ardorware`:

```bash
forge install Uniswap/v4-core Uniswap/v4-periphery
```

Do not copy Uniswap source into `src/`. If a later compile says a remapping is missing, install that one dependency and commit it. Do not vendor it by pasting files.

- [ ] **Step 3: Write `src/TestUSDC.sol`**

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

contract TestUSDC {
    string public constant name = "USD Coin";
    string public constant symbol = "USDC";
    uint8 public constant decimals = 6;

    uint256 public totalSupply;
    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    event Transfer(address indexed from, address indexed to, uint256 amount);
    event Approval(address indexed owner, address indexed spender, uint256 amount);

    function mint(address to, uint256 amount) external {
        totalSupply += amount;
        balanceOf[to] += amount;
        emit Transfer(address(0), to, amount);
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        allowance[msg.sender][spender] = amount;
        emit Approval(msg.sender, spender, amount);
        return true;
    }

    function transfer(address to, uint256 amount) external returns (bool) {
        _transfer(msg.sender, to, amount);
        return true;
    }

    function transferFrom(address from, address to, uint256 amount) external returns (bool) {
        uint256 allowed = allowance[from][msg.sender];
        if (allowed != type(uint256).max) allowance[from][msg.sender] = allowed - amount;
        _transfer(from, to, amount);
        return true;
    }

    function _transfer(address from, address to, uint256 amount) internal {
        balanceOf[from] -= amount;
        balanceOf[to] += amount;
        emit Transfer(from, to, amount);
    }
}
```

- [ ] **Step 4: Write the failing decimals test in `test/Vectors.t.sol`**

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Test} from "forge-std/Test.sol";
import {TestUSDC} from "../src/TestUSDC.sol";

contract VectorsTest is Test {
    TestUSDC internal usdc;

    function setUp() public {
        usdc = new TestUSDC();
    }

    function test_usdcHasSixDecimals() public {
        assertEq(usdc.decimals(), 6);
        usdc.mint(address(this), 1_000_000);
        assertEq(usdc.balanceOf(address(this)), 1_000_000);
    }
}
```

Delete the three Counter files.

- [ ] **Step 5: Run the test**

```bash
forge test --match-contract VectorsTest -vv
```

Expected: PASS. If `solc 0.8.26` is missing, stop and say so. Do not change the compiler version.

- [ ] **Step 6: Commit**

From the git root:

```bash
git add contracts/ardorware/foundry.toml contracts/ardorware/.gitignore \
  contracts/ardorware/src/TestUSDC.sol contracts/ardorware/test/Vectors.t.sol \
  contracts/ardorware/lib contracts/ardorware/.gitmodules
git add -u contracts/ardorware/src/Counter.sol contracts/ardorware/test/Counter.t.sol \
  contracts/ardorware/script/Counter.s.sol
git commit -m "add test USDC and v4 dependencies"
```

---

### Task 2: Splitter

**Files:**
- Create: `contracts/ardorware/src/Splitter.sol`
- Modify: `contracts/ardorware/test/Vectors.t.sol`

**Interfaces:**
- Consumes: `TestUSDC`.
- Produces: `Splitter.account`, `withdrawFees`, `setClerk`, `attributedRebate`, `feeBalance`, `setPot`.

`setPot` exists once so the splitter and the pot can point at each other. The deployer (the test contract, later the script) calls it before any `account`. A second call reverts.

- [ ] **Step 1: Add failing splitter tests to `VectorsTest`**

Keep the USDC test. Add:

```solidity
import {Splitter} from "../src/Splitter.sol";

address internal provider = address(0xB0B);
address internal clerk = address(0xC1E4);
Splitter internal splitter;

function setUp() public {
    usdc = new TestUSDC();
    splitter = new Splitter(usdc, provider, clerk);
    splitter.setPot(address(0xB07));
}

function test_accountSplitsFeeAndRebate() public {
    usdc.mint(address(splitter), 1_000_000);
    vm.prank(clerk);
    splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
    assertEq(splitter.feeBalance(), 900_000);
    assertEq(splitter.attributedRebate(bytes32("pay-1")), 100_000);
    assertEq(usdc.balanceOf(address(0xB07)), 100_000);
    assertEq(usdc.balanceOf(address(splitter)), 900_000);
}

function test_withdrawFeesOnlyAttributed() public {
    usdc.mint(address(splitter), 1_000_000);
    vm.prank(clerk);
    splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
    vm.prank(provider);
    splitter.withdrawFees(provider, 900_000);
    assertEq(usdc.balanceOf(provider), 900_000);
    assertEq(splitter.feeBalance(), 0);
    vm.prank(provider);
    vm.expectRevert();
    splitter.withdrawFees(provider, 1);
}

function test_nonClerkCannotAccount() public {
    usdc.mint(address(splitter), 1_000_000);
    vm.expectRevert();
    splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
}

function test_amountsMustSum() public {
    usdc.mint(address(splitter), 1_000_000);
    vm.prank(clerk);
    vm.expectRevert();
    splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 1, 1);
}

function test_secondAccountReverts() public {
    usdc.mint(address(splitter), 2_000_000);
    vm.prank(clerk);
    splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
    vm.prank(clerk);
    vm.expectRevert();
    splitter.account(bytes32("pay-1"), address(0xA11CE), 1_000_000, 900_000, 100_000);
}
```

`setUp` now takes a pot address that is not a contract. `account` only transfers USDC; it does not call the pot. `address(0xB07)` can receive ERC-20 transfers. That is enough until Task 4.

- [ ] **Step 2: Run the tests and confirm they fail to compile**

```bash
forge test --match-contract VectorsTest -vv
```

- [ ] **Step 3: Write `src/Splitter.sol`**

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {TestUSDC} from "./TestUSDC.sol";

contract Splitter {
    error PaymentAlreadyAccounted(bytes32 paymentId);
    error AmountsDoNotSum(uint256 fee, uint256 rebate, uint256 usdcAmount);
    error InsufficientUnattributed(uint256 have, uint256 need);
    error NotClerk(address caller);
    error NotProvider(address caller);
    error PotAlreadySet();
    error ZeroAmount();

    event Accounted(bytes32 indexed paymentId, address indexed payer, uint256 fee, uint256 rebate);
    event FeeWithdrawn(address indexed to, uint256 amount);

    TestUSDC public immutable usdc;
    address public immutable provider;
    address public clerk;
    address public pot;
    address public deployer;
    uint256 public feeBalance;
    mapping(bytes32 => uint256) public attributedRebate;
    mapping(bytes32 => bool) private accounted;

    constructor(TestUSDC usdc_, address provider_, address clerk_) {
        if (address(usdc_) == address(0) || provider_ == address(0) || clerk_ == address(0)) revert ZeroAmount();
        usdc = usdc_;
        provider = provider_;
        clerk = clerk_;
        deployer = msg.sender;
    }

    function setPot(address next) external {
        if (msg.sender != deployer) revert NotProvider(msg.sender);
        if (next == address(0) || pot != address(0)) revert PotAlreadySet();
        pot = next;
        deployer = address(0);
    }

    function account(bytes32 paymentId, address payer, uint256 usdcAmount, uint256 fee, uint256 rebate) external {
        if (msg.sender != clerk) revert NotClerk(msg.sender);
        if (pot == address(0) || usdcAmount == 0) revert ZeroAmount();
        if (accounted[paymentId]) revert PaymentAlreadyAccounted(paymentId);
        if (fee + rebate != usdcAmount) revert AmountsDoNotSum(fee, rebate, usdcAmount);
        uint256 unattributed = usdc.balanceOf(address(this)) - feeBalance;
        if (unattributed < usdcAmount) revert InsufficientUnattributed(unattributed, usdcAmount);
        accounted[paymentId] = true;
        attributedRebate[paymentId] = rebate;
        feeBalance += fee;
        if (rebate > 0) usdc.transfer(pot, rebate);
        emit Accounted(paymentId, payer, fee, rebate);
    }

    function withdrawFees(address to, uint256 amount) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (to == address(0) || amount == 0 || amount > feeBalance) {
            revert InsufficientUnattributed(feeBalance, amount);
        }
        feeBalance -= amount;
        usdc.transfer(to, amount);
        emit FeeWithdrawn(to, amount);
    }

    function setClerk(address next) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (next == address(0)) revert NotClerk(next);
        clerk = next;
    }
}
```

- [ ] **Step 4: Run the tests**

```bash
forge test --match-contract VectorsTest -vv
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add contracts/ardorware/src/Splitter.sol contracts/ardorware/test/Vectors.t.sol
git commit -m "add the USDC splitter"
```

---

### Task 3: Points token

**Files:**
- Create: `contracts/ardorware/src/PointsToken.sol`
- Modify: `contracts/ardorware/test/Vectors.t.sol`

**Interfaces:**
- Produces: ERC-20 `Reward Points` / `RPTS`, 18 decimals. `mint` and `burn` are pot-only. `setPot` once, by the deployer. Until `setResale(true, hook, poolManager)`, every `transfer` and `transferFrom` reverts.

Resale rules, used in Task 5. Implement them now:

- While `resaleOpen` is false, no holder transfer succeeds.
- While `resaleOpen` is true, a holder may transfer to `poolManager` or `hook`.
- While `resaleOpen` is true, `poolManager` and `hook` may transfer to any address.
- Any other transfer reverts, including holder to holder, and holder to the pot.
- `mint` and `burn` do not go through `_transfer`.

`setResale` is provider-only. The first call stores `hook` and `poolManager`. A later call may change `open` and must pass the same two addresses.

- [ ] **Step 1: Add failing token tests**

```solidity
import {PointsToken} from "../src/PointsToken.sol";

PointsToken internal points;

function setUp() public {
    usdc = new TestUSDC();
    points = new PointsToken(provider);
    splitter = new Splitter(usdc, provider, clerk);
    splitter.setPot(address(0xB07));
}

function test_holderTransferRevertsBeforeResale() public {
    points.setPot(address(this));
    points.mint(address(0xA11CE), 10e18);
    vm.prank(address(0xA11CE));
    vm.expectRevert();
    points.transfer(address(0xB0B), 1e18);
}

function test_onlyPotMints() public {
    points.setPot(address(this));
    vm.prank(address(0xA11CE));
    vm.expectRevert();
    points.mint(address(0xA11CE), 1);
}
```

`setPot(address(this))` makes the test contract the pot, so it can call `mint`.

- [ ] **Step 2: Confirm the new tests fail to compile**

```bash
forge test --match-test test_holderTransferRevertsBeforeResale -vv
```

- [ ] **Step 3: Write `src/PointsToken.sol`**

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

contract PointsToken {
    error NotPot(address caller);
    error TransferClosed(address from, address to);
    error NotProvider(address caller);
    error ResaleBound(address hook, address poolManager);
    error PotAlreadySet();

    event Transfer(address indexed from, address indexed to, uint256 amount);
    event Approval(address indexed owner, address indexed spender, uint256 amount);

    string public constant name = "Reward Points";
    string public constant symbol = "RPTS";
    uint8 public constant decimals = 18;

    uint256 public totalSupply;
    mapping(address => uint256) public balanceOf;
    mapping(address => mapping(address => uint256)) public allowance;

    address public pot;
    address public hook;
    address public poolManager;
    address public immutable provider;
    bool public resaleOpen;
    address public deployer;

    constructor(address provider_) {
        if (provider_ == address(0)) revert NotProvider(provider_);
        provider = provider_;
        deployer = msg.sender;
    }

    function setPot(address next) external {
        if (msg.sender != deployer) revert NotPot(msg.sender);
        if (next == address(0) || pot != address(0)) revert PotAlreadySet();
        pot = next;
        deployer = address(0);
    }

    function setResale(bool open, address hook_, address poolManager_) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (hook == address(0)) {
            if (hook_ == address(0) || poolManager_ == address(0)) revert ResaleBound(hook_, poolManager_);
            hook = hook_;
            poolManager = poolManager_;
        } else if (hook_ != hook || poolManager_ != poolManager) {
            revert ResaleBound(hook_, poolManager_);
        }
        resaleOpen = open;
    }

    function mint(address to, uint256 amount) external {
        if (msg.sender != pot) revert NotPot(msg.sender);
        totalSupply += amount;
        balanceOf[to] += amount;
        emit Transfer(address(0), to, amount);
    }

    function burn(address from, uint256 amount) external {
        if (msg.sender != pot) revert NotPot(msg.sender);
        balanceOf[from] -= amount;
        totalSupply -= amount;
        emit Transfer(from, address(0), amount);
    }

    function approve(address spender, uint256 amount) external returns (bool) {
        allowance[msg.sender][spender] = amount;
        emit Approval(msg.sender, spender, amount);
        return true;
    }

    function transfer(address to, uint256 amount) external returns (bool) {
        _transfer(msg.sender, to, amount);
        return true;
    }

    function transferFrom(address from, address to, uint256 amount) external returns (bool) {
        uint256 allowed = allowance[from][msg.sender];
        if (allowed != type(uint256).max) allowance[from][msg.sender] = allowed - amount;
        _transfer(from, to, amount);
        return true;
    }

    function _transfer(address from, address to, uint256 amount) internal {
        if (!_open(from, to)) revert TransferClosed(from, to);
        balanceOf[from] -= amount;
        balanceOf[to] += amount;
        emit Transfer(from, to, amount);
    }

    function _open(address from, address to) internal view returns (bool) {
        if (!resaleOpen) return false;
        if (to == poolManager || to == hook) return true;
        if (from == poolManager || from == hook) return true;
        return false;
    }
}
```

- [ ] **Step 4: Run VectorsTest**

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add contracts/ardorware/src/PointsToken.sol contracts/ardorware/test/Vectors.t.sol
git commit -m "add the points token"
```

---

### Task 4: Pot and the nine vectors

**Files:**
- Create: `contracts/ardorware/src/Pot.sol`
- Modify: `contracts/ardorware/test/Vectors.t.sol`

**Interfaces:**
- Consumes: `Splitter.attributedRebate`, `PointsToken.mint`, `PointsToken.burn`.
- Produces: the tollgate trio plus `burn`, `settleExpired`, `sweep`, `livePoints`, `usdcHeld`, `pointsAlive`, `setHook`, `setPointsPerUsdc`, `setExpirySeconds`.

`transferLots` is Task 5. Do not add it here.

Deploy order in `setUp`:

```solidity
points = new PointsToken(provider);
splitter = new Splitter(usdc, provider, clerk);
pot = new Pot(usdc, points, splitter, provider, clerk, 100, 7 days);
splitter.setPot(address(pot));
points.setPot(address(pot));
```

`Pot` calls `splitter.attributedRebate` and `pointsToken.mint` / `burn`. Wire both `setPot` calls before any payment.

Mint rule:

```solidity
uint256 pointsOut = rebateUsdc * pointsPerUsdc / 1_000_000;
```

There is no points argument. `pointsOut == 0` reverts. The clerk is the only minter. `attributedRebate(paymentId)` must equal `rebateUsdc`. The pot's USDC balance must be at least `usdcHeld + rebateUsdc` because the splitter already transferred the rebate. Then add `rebateUsdc` to `usdcHeld` and `pointsOut` to `pointsAlive`. `expiresAt` is `block.timestamp + expirySeconds`. Mint `pointsOut * 1e18` tokens in the same transaction.

Burn rule: the payer or the clerk. Soonest `expiresAt` among lots with `expiresAt > block.timestamp` and `remaining > 0`. Equal expiry: lower index first. Liability uses the pre-burn totals. Subtract liability from `usdcHeld`. Do not transfer USDC. Burn `points * 1e18` tokens. The same `paymentId` reverts the second time.

`settleExpired(payer)` is permissionless. It zeros remaining on lots with `expiresAt <= block.timestamp`, subtracts that sum from `pointsAlive`, burns the matching tokens, and leaves `usdcHeld`. It does not run for `pointsToken.poolManager()` once that address is set. Until Task 5 that address is zero, so the check is `poolManager != address(0) && payer == poolManager`.

`sweep` reverts while `pointsAlive != 0`. Otherwise it transfers `usdcHeld` to `provider`, sets `usdcHeld` to `0`, and emits `Swept`. A second call transfers `0` and does not revert.

`quote`:

```solidity
if (pointsAlive == 0 && usdcHeld == 0) return ceil(usdcValue * pointsPerUsdc / 1_000_000);
if (pointsAlive == 0 || usdcHeld == 0) revert QuoteUnavailable();
return ceil(usdcValue * pointsAlive / usdcHeld);
```

`ceil` is `(n == 0) ? 0 : (n - 1) / d + 1`.

- [ ] **Step 1: Replace the payment tests with the vector tests**

Keep `test_usdcHasSixDecimals`. Replace the two token tests from Task 3 with these, because `setPot` can run only once and the pot is now the real `Pot`:

```solidity
function test_holderTransferRevertsBeforeResale() public {
    _pay(address(0xA11CE), bytes32("xfer"), 100_000, 100_000);
    vm.prank(address(0xA11CE));
    vm.expectRevert();
    points.transfer(address(0xB0B), 1e18);
}

function test_onlyPotMints() public {
    vm.prank(address(0xA11CE));
    vm.expectRevert();
    points.mint(address(0xA11CE), 1);
}
```

Add this helper and the nine tests:

```solidity
function _pay(address payer, bytes32 id, uint256 price, uint256 rebate) internal {
    usdc.mint(address(splitter), price);
    vm.prank(clerk);
    splitter.account(id, payer, price, price - rebate, rebate);
    vm.prank(clerk);
    pot.mint(id, payer, rebate);
}

function test_vector1_emptyQuote() public {
    assertEq(pot.quote(1_000_000), 100);
}

function test_vector2_rebateMintsTen() public {
    _pay(address(0xA11CE), bytes32("v2"), 1_000_000, 100_000);
    assertEq(splitter.feeBalance(), 900_000);
    assertEq(pot.usdcHeld(), 100_000);
    assertEq(pot.livePoints(address(0xA11CE)), 10);
    assertEq(points.balanceOf(address(0xA11CE)), 10e18);
    assertEq(usdc.balanceOf(address(pot)), 100_000);
    vm.prank(provider);
    splitter.withdrawFees(provider, 900_000);
    assertEq(usdc.balanceOf(address(pot)), 100_000);
}

function test_vector3_tenMints() public {
    for (uint256 i = 0; i < 10; i++) {
        _pay(address(0xA11CE), bytes32(i + 1), 1_000_000, 1_000_000);
    }
    assertEq(pot.usdcHeld(), 10_000_000);
    assertEq(pot.pointsAlive(), 1000);
    assertEq(pot.quote(1_000_000), 100);
}

function test_vector4_expiryLeavesUsdc() public {
    vm.prank(provider);
    pot.setExpirySeconds(30 days);
    _pay(address(0xA11CE), bytes32("long"), 9_500_000, 9_500_000); // 950 points
    vm.prank(provider);
    pot.setExpirySeconds(1);
    _pay(address(0xA11CE), bytes32("short"), 500_000, 500_000); // 50 points
    vm.warp(block.timestamp + 2);
    pot.settleExpired(address(0xA11CE));
    assertEq(pot.usdcHeld(), 10_000_000);
    assertEq(usdc.balanceOf(address(pot)), 10_000_000);
    assertEq(pot.pointsAlive(), 950);
    assertEq(pot.livePoints(address(0xA11CE)), 950);
    assertEq(points.balanceOf(address(0xA11CE)), 950e18);
    assertEq(pot.quote(1_000_000), 95);
}

function test_vector5_burnLeavesRate() public {
    // Build the vector 4 state, then burn.
    vm.prank(provider);
    pot.setExpirySeconds(30 days);
    _pay(address(0xA11CE), bytes32("long"), 9_500_000, 9_500_000);
    vm.prank(provider);
    pot.setExpirySeconds(1);
    _pay(address(0xA11CE), bytes32("short"), 500_000, 500_000);
    vm.warp(block.timestamp + 2);
    pot.settleExpired(address(0xA11CE));
    uint256 potUsdcBefore = usdc.balanceOf(address(pot));
    vm.prank(address(0xA11CE));
    pot.burn(bytes32("spend"), address(0xA11CE), 95);
    assertEq(pot.usdcHeld(), 9_000_000);
    assertEq(usdc.balanceOf(address(pot)), potUsdcBefore);
    assertEq(pot.pointsAlive(), 855);
    assertEq(pot.quote(1_000_000), 95);
}

function test_vector6_newMintWalksTowardPeg() public {
    vm.prank(provider);
    pot.setExpirySeconds(30 days);
    _pay(address(0xA11CE), bytes32("long"), 9_500_000, 9_500_000);
    vm.prank(provider);
    pot.setExpirySeconds(1);
    _pay(address(0xA11CE), bytes32("short"), 500_000, 500_000);
    vm.warp(block.timestamp + 2);
    pot.settleExpired(address(0xA11CE));
    vm.prank(address(0xA11CE));
    pot.burn(bytes32("spend"), address(0xA11CE), 95);
    vm.prank(provider);
    pot.setExpirySeconds(30 days);
    _pay(address(0xB0B2), bytes32("fresh"), 1_000_000, 1_000_000);
    assertEq(pot.usdcHeld(), 10_000_000);
    assertEq(pot.pointsAlive(), 955);
    assertEq(pot.quote(1_000_000), 96);
}

function test_vector7_burnOnce() public {
    _pay(address(0xA11CE), bytes32("cash"), 1_000_000, 1_000_000);
    vm.prank(address(0xA11CE));
    pot.burn(bytes32("spend"), address(0xA11CE), 10);
    vm.prank(address(0xA11CE));
    vm.expectRevert();
    pot.burn(bytes32("spend"), address(0xA11CE), 10);
    assertEq(pot.livePoints(address(0xA11CE)), 90);
}

function test_vector8_notTheStickerPrice() public {
    _pay(address(0xA11CE), bytes32("v8"), 1_000_000, 100_000);
    assertEq(pot.livePoints(address(0xA11CE)), 10);
    assertEq(points.balanceOf(address(0xA11CE)), 10e18);
}

function test_vector9_sweep() public {
    vm.prank(provider);
    pot.setExpirySeconds(1);
    _pay(address(0xA11CE), bytes32("v9"), 1_000_000, 1_000_000);
    vm.expectRevert();
    pot.sweep();
    vm.warp(block.timestamp + 2);
    pot.settleExpired(address(0xA11CE));
    pot.sweep();
    assertEq(usdc.balanceOf(provider), 1_000_000);
    assertEq(pot.usdcHeld(), 0);
    assertEq(usdc.balanceOf(address(pot)), 0);
    pot.sweep();
    assertEq(usdc.balanceOf(provider), 1_000_000);
}

function test_soonestLotBurnsFirst() public {
    vm.prank(provider);
    pot.setExpirySeconds(10);
    _pay(address(0xA11CE), bytes32("early"), 100_000, 100_000); // 10 points, expires sooner
    vm.prank(provider);
    pot.setExpirySeconds(30 days);
    _pay(address(0xA11CE), bytes32("later"), 100_000, 100_000); // 10 points
    vm.prank(address(0xA11CE));
    pot.burn(bytes32("spend-early"), address(0xA11CE), 10);
    vm.warp(block.timestamp + 11);
    pot.settleExpired(address(0xA11CE));
    // The burn took the soon lot. The later lot is still live, so expiry clears nothing.
    assertEq(pot.livePoints(address(0xA11CE)), 10);
    assertEq(pot.pointsAlive(), 10);
}

function test_nonClerkMintReverts() public {
    usdc.mint(address(splitter), 100_000);
    vm.prank(clerk);
    splitter.account(bytes32("x"), address(0xA11CE), 100_000, 0, 100_000);
    vm.expectRevert();
    pot.mint(bytes32("x"), address(0xA11CE), 100_000);
}

function test_mintWithoutAttributionReverts() public {
    vm.prank(clerk);
    vm.expectRevert();
    pot.mint(bytes32("missing"), address(0xA11CE), 100_000);
}

function test_burnedTopic() public pure {
    assertEq(
        keccak256("Burned(bytes32,address,uint256,uint256)"),
        0x3187123ab5e689048d13e73f57109981a73f794e6be438986401ebfd9e940f9a
    );
}

function test_quoteRevertsWhenOnlyUsdcRemains() public {
    vm.prank(provider);
    pot.setExpirySeconds(1);
    _pay(address(0xA11CE), bytes32("q"), 1_000_000, 1_000_000);
    vm.warp(block.timestamp + 2);
    pot.settleExpired(address(0xA11CE));
    vm.expectRevert();
    pot.quote(1_000_000);
}
```

Changing `pointsPerUsdc` does not rewrite old lots. Add:

```solidity
function test_pegChangeDoesNotRewriteLots() public {
    _pay(address(0xA11CE), bytes32("old"), 100_000, 100_000);
    vm.prank(provider);
    pot.setPointsPerUsdc(50);
    assertEq(pot.livePoints(address(0xA11CE)), 10);
    _pay(address(0xA11CE), bytes32("new"), 100_000, 100_000);
    assertEq(pot.livePoints(address(0xA11CE)), 15);
}
```

- [ ] **Step 2: Run and confirm compile failure**

```bash
forge test --match-contract VectorsTest -vv
```

- [ ] **Step 3: Write `src/Pot.sol`**

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {TestUSDC} from "./TestUSDC.sol";
import {Splitter} from "./Splitter.sol";
import {PointsToken} from "./PointsToken.sol";

contract Pot {
    struct Lot {
        uint256 remaining;
        uint64 expiresAt;
    }

    error NotClerk(address caller);
    error NotProvider(address caller);
    error NotHook(address caller);
    error PaymentAlreadyMinted(bytes32 paymentId);
    error PaymentAlreadyBurned(bytes32 paymentId);
    error RebateNotAttributed(bytes32 paymentId);
    error MintExceedsBacking(uint256 points, uint256 usdcHeld);
    error InsufficientLivePoints(address payer, uint256 have, uint256 need);
    error SweepWhilePointsAlive(uint256 pointsAlive);
    error ZeroAmount();
    error QuoteUnavailable();
    error PoolInventory(address payer);

    event Minted(bytes32 indexed paymentId, address indexed payer, uint256 points, uint64 expiresAt);
    event Burned(bytes32 indexed paymentId, address indexed payer, uint256 points, uint256 usdcLiability);
    event Expired(address indexed payer, uint256 points);
    event Swept(address indexed provider, uint256 usdc);

    TestUSDC public immutable usdc;
    PointsToken public immutable pointsToken;
    Splitter public immutable splitter;
    address public immutable provider;
    address public immutable clerk;
    address public hook;
    uint256 public pointsPerUsdc;
    uint64 public expirySeconds;
    uint256 public usdcHeld;
    uint256 public pointsAlive;

    mapping(bytes32 => bool) public mintedId;
    mapping(bytes32 => bool) public burnedId;
    mapping(address => Lot[]) private lots;

    constructor(
        TestUSDC usdc_,
        PointsToken pointsToken_,
        Splitter splitter_,
        address provider_,
        address clerk_,
        uint256 pointsPerUsdc_,
        uint64 expirySeconds_
    ) {
        if (
            address(usdc_) == address(0) || address(pointsToken_) == address(0) || address(splitter_) == address(0)
                || provider_ == address(0) || clerk_ == address(0) || pointsPerUsdc_ == 0 || expirySeconds_ == 0
        ) revert ZeroAmount();
        usdc = usdc_;
        pointsToken = pointsToken_;
        splitter = splitter_;
        provider = provider_;
        clerk = clerk_;
        pointsPerUsdc = pointsPerUsdc_;
        expirySeconds = expirySeconds_;
    }

    function quote(uint256 usdcValue) external view returns (uint256) {
        if (usdcValue == 0) revert ZeroAmount();
        if (pointsAlive == 0 && usdcHeld == 0) return _ceil(usdcValue * pointsPerUsdc, 1_000_000);
        if (pointsAlive == 0 || usdcHeld == 0) revert QuoteUnavailable();
        return _ceil(usdcValue * pointsAlive, usdcHeld);
    }

    function livePoints(address payer) public view returns (uint256 sum) {
        Lot[] storage list = lots[payer];
        uint256 n = list.length;
        for (uint256 i = 0; i < n; i++) {
            if (list[i].remaining > 0 && list[i].expiresAt > block.timestamp) sum += list[i].remaining;
        }
    }

    function mint(bytes32 paymentId, address payer, uint256 rebateUsdc) external {
        if (msg.sender != clerk) revert NotClerk(msg.sender);
        if (payer == address(0) || rebateUsdc == 0) revert ZeroAmount();
        if (mintedId[paymentId]) revert PaymentAlreadyMinted(paymentId);
        if (splitter.attributedRebate(paymentId) != rebateUsdc) revert RebateNotAttributed(paymentId);
        uint256 pointsOut = rebateUsdc * pointsPerUsdc / 1_000_000;
        if (pointsOut == 0) revert ZeroAmount();
        uint256 balance = usdc.balanceOf(address(this));
        if (balance < usdcHeld + rebateUsdc) revert MintExceedsBacking(pointsOut, usdcHeld);
        uint256 heldAfter = usdcHeld + rebateUsdc;
        uint256 aliveAfter = pointsAlive + pointsOut;
        if (aliveAfter * 1_000_000 / pointsPerUsdc > heldAfter) revert MintExceedsBacking(pointsOut, heldAfter);
        usdcHeld = heldAfter;
        pointsAlive = aliveAfter;
        mintedId[paymentId] = true;
        uint64 expiresAt = uint64(block.timestamp) + expirySeconds;
        lots[payer].push(Lot({remaining: pointsOut, expiresAt: expiresAt}));
        pointsToken.mint(payer, pointsOut * 1e18);
        emit Minted(paymentId, payer, pointsOut, expiresAt);
    }

    function burn(bytes32 paymentId, address payer, uint256 points) external {
        if (msg.sender != payer && msg.sender != clerk) revert NotClerk(msg.sender);
        if (burnedId[paymentId]) revert PaymentAlreadyBurned(paymentId);
        if (points == 0 || pointsAlive == 0 || usdcHeld == 0) revert ZeroAmount();
        uint256 liability = points * usdcHeld / pointsAlive;
        _take(payer, points);
        pointsAlive -= points;
        usdcHeld -= liability;
        burnedId[paymentId] = true;
        pointsToken.burn(payer, points * 1e18);
        emit Burned(paymentId, payer, points, liability);
    }

    function settleExpired(address payer) external {
        address inventory = pointsToken.poolManager();
        if (inventory != address(0) && payer == inventory) revert PoolInventory(payer);
        Lot[] storage list = lots[payer];
        uint256 cleared;
        uint256 n = list.length;
        for (uint256 i = 0; i < n; i++) {
            if (list[i].remaining > 0 && list[i].expiresAt <= block.timestamp) {
                cleared += list[i].remaining;
                list[i].remaining = 0;
            }
        }
        if (cleared == 0) return;
        pointsAlive -= cleared;
        pointsToken.burn(payer, cleared * 1e18);
        emit Expired(payer, cleared);
    }

    function sweep() external {
        if (pointsAlive != 0) revert SweepWhilePointsAlive(pointsAlive);
        uint256 amount = usdcHeld;
        usdcHeld = 0;
        if (amount > 0) usdc.transfer(provider, amount);
        emit Swept(provider, amount);
    }

    function setPointsPerUsdc(uint256 next) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (next == 0) revert ZeroAmount();
        pointsPerUsdc = next;
    }

    function setExpirySeconds(uint64 next) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (next == 0) revert ZeroAmount();
        expirySeconds = next;
    }

    function setHook(address next) external {
        if (msg.sender != provider) revert NotProvider(msg.sender);
        if (next == address(0)) revert ZeroAmount();
        hook = next;
    }

    function _take(address owner, uint256 points) internal {
        uint256 have = livePoints(owner);
        if (have < points) revert InsufficientLivePoints(owner, have, points);
        uint256 left = points;
        Lot[] storage list = lots[owner];
        while (left > 0) {
            uint256 best = type(uint256).max;
            uint64 bestExp = type(uint64).max;
            uint256 n = list.length;
            for (uint256 i = 0; i < n; i++) {
                if (list[i].remaining == 0 || list[i].expiresAt <= block.timestamp) continue;
                if (list[i].expiresAt < bestExp || (list[i].expiresAt == bestExp && i < best)) {
                    best = i;
                    bestExp = list[i].expiresAt;
                }
            }
            uint256 chunk = list[best].remaining;
            if (chunk > left) chunk = left;
            list[best].remaining -= chunk;
            left -= chunk;
        }
    }

    function _ceil(uint256 n, uint256 d) internal pure returns (uint256) {
        if (n == 0) return 0;
        return (n - 1) / d + 1;
    }
}
```

`_take` is private to burn for now. Task 5 needs the slices it removed. When you edit it in Task 5, keep this selection order.

- [ ] **Step 4: Run the tests**

```bash
forge test --match-contract VectorsTest -vv
```

Expected: all PASS. Vector 5's pot USDC token balance is unchanged by the burn. Vector 2's pot balance stays `100_000` after the fee withdrawal.

- [ ] **Step 5: Commit**

```bash
git add contracts/ardorware/src/Pot.sol contracts/ardorware/test/Vectors.t.sol
git commit -m "add the points pot"
```

---

### Task 5: Lot transfers for resale

**Files:**
- Modify: `contracts/ardorware/src/Pot.sol`
- Modify: `contracts/ardorware/test/Vectors.t.sol`

**Interfaces:**
- Produces: `Pot.transferLots(address from, address to, uint256 points)`. Hook-only once `setHook` is set. Moves soonest-expiring live lots. Does not change `usdcHeld` or `pointsAlive`. Does not move tokens.

Change `_take` so it also returns the slices it removed. `burn` ignores the slices. `transferLots` pushes those slices onto `to` with the same `expiresAt`.

```solidity
function _take(address owner, uint256 points)
    internal
    returns (uint256[] memory amounts, uint64[] memory expiries, uint256 count)
{
    uint256 have = livePoints(owner);
    if (have < points) revert InsufficientLivePoints(owner, have, points);
    uint256 n = lots[owner].length;
    amounts = new uint256[](n);
    expiries = new uint64[](n);
    uint256 left = points;
    while (left > 0) {
        uint256 best = type(uint256).max;
        uint64 bestExp = type(uint64).max;
        Lot[] storage list = lots[owner];
        uint256 len = list.length;
        for (uint256 i = 0; i < len; i++) {
            if (list[i].remaining == 0 || list[i].expiresAt <= block.timestamp) continue;
            if (list[i].expiresAt < bestExp || (list[i].expiresAt == bestExp && i < best)) {
                best = i;
                bestExp = list[i].expiresAt;
            }
        }
        uint256 chunk = list[best].remaining;
        if (chunk > left) chunk = left;
        list[best].remaining -= chunk;
        amounts[count] = chunk;
        expiries[count] = bestExp;
        count++;
        left -= chunk;
    }
}

function transferLots(address from, address to, uint256 points) external {
    if (msg.sender != hook || hook == address(0)) revert NotHook(msg.sender);
    if (!pointsToken.resaleOpen()) revert NotHook(msg.sender);
    if (from == address(0) || to == address(0) || from == to || points == 0) revert ZeroAmount();
    (uint256[] memory amounts, uint64[] memory expiries, uint256 count) = _take(from, points);
    for (uint256 i = 0; i < count; i++) {
        lots[to].push(Lot({remaining: amounts[i], expiresAt: expiries[i]}));
    }
}
```

Update `burn` so it still compiles. A tuple return cannot be ignored. Keep the burn behavior and discard the slices:

```solidity
(uint256[] memory amounts, uint64[] memory expiries, uint256 count) = _take(payer, points);
amounts;
expiries;
count;
```

- [ ] **Step 1: Add the tests**

```solidity
function test_transferLotsMovesSoonestFirst() public {
    address seller = address(0xA11CE);
    address inventory = address(0xF00D);
    vm.prank(provider);
    pot.setHook(address(this));
    vm.prank(provider);
    points.setResale(true, address(this), inventory);
    vm.prank(provider);
    pot.setExpirySeconds(10);
    _pay(seller, bytes32("early"), 100_000, 100_000); // 10 points
    vm.prank(provider);
    pot.setExpirySeconds(30 days);
    _pay(seller, bytes32("later"), 100_000, 100_000); // 10 points
    uint256 held = pot.usdcHeld();
    uint256 alive = pot.pointsAlive();
    pot.transferLots(seller, inventory, 10);
    assertEq(pot.livePoints(seller), 10);
    assertEq(pot.livePoints(inventory), 10);
    assertEq(pot.usdcHeld(), held);
    assertEq(pot.pointsAlive(), alive);
    assertEq(points.balanceOf(seller), 20e18);
    vm.warp(block.timestamp + 11);
    // The moved lot kept the early expiry. Do not settleExpired(inventory):
    // inventory is the pool manager, and that call must revert.
    assertEq(pot.livePoints(inventory), 0);
    assertEq(pot.livePoints(seller), 10);
    assertEq(pot.pointsAlive(), 20);
}

function test_strangerCannotTransferLots() public {
    vm.prank(provider);
    pot.setHook(address(0xBEEF));
    vm.expectRevert();
    pot.transferLots(address(0xA11CE), address(0xB0B), 1);
}

function test_settleExpiredRejectsPoolManager() public {
    vm.prank(provider);
    points.setResale(true, address(0xBEEF), address(0xF00));
    vm.expectRevert();
    pot.settleExpired(address(0xF00));
}

function test_resaleLetsPoolManagerSendPointsBack() public {
    address inventory = address(0xF00);
    vm.prank(provider);
    points.setResale(true, address(0xBEEF), inventory);
    _pay(address(this), bytes32("lp"), 100_000, 100_000);
    points.transfer(inventory, 10e18);
    vm.prank(inventory);
    points.transfer(address(0xA11CE), 1e18);
    assertEq(points.balanceOf(address(0xA11CE)), 1e18);
}
```

`test_transferLotsMovesSoonestFirst` calls `pot.transferLots` from the test contract, so `setHook(address(this))` is required. The token balances do not move inside `transferLots`. The test that transfers tokens is separate, and it uses the test contract as the holder.

`test_resaleLetsPoolManagerSendPointsBack` needs the test contract to hold points and to be allowed to transfer to `inventory`. The holder is `address(this)`, and `to == poolManager`, so `_open` allows it.

- [ ] **Step 2: Implement, run VectorsTest, commit**

```bash
forge test --match-contract VectorsTest -vv
git add contracts/ardorware/src/Pot.sol contracts/ardorware/test/Vectors.t.sol
git commit -m "move lots on resale"
```

Expected: PASS. `transferLots` does not change `usdcHeld` or `pointsAlive`. After the warp, `livePoints` on the inventory address is `0` and `pointsAlive` is still `20`. `test_settleExpiredRejectsPoolManager` does not need a prior mint.

---

### Task 6: Floor math

**Files:**
- Create: `contracts/ardorware/src/Floor.sol`
- Create: `contracts/ardorware/test/Floor.t.sol`

**Interfaces:**
- Produces: `Floor.usdcPerWholePoint`, `Floor.tooCheap`, `Floor.sqrtPriceX96`.

The pot rate in whole points per 1 USDC is `quote(1_000_000)`. The floor used by the hook is the inverse, in atomic USDC per one whole point:

- Both zero: `ceil(1_000_000 / pointsPerUsdc)`. At peg `100` that is `10000`.
- `pointsAlive == 0` and `usdcHeld != 0`: revert `QuoteUnavailable`.
- Otherwise: `usdcHeld / pointsAlive` (floor division). `10_000_000 / 950 == 10526`.

Uniswap price is `currency1 / currency0`, stored as `sqrtPriceX96 = sqrt(currency1 / currency0) * 2^96`.

Points and USDC use different decimals. One whole point is `1e18` raw points. The raw price at the floor is:

- Points is currency0, USDC is currency1: USDC raw per points raw = `usdcPerWholePoint / 1e18`. A cheaper pool has a smaller sqrt price.
- USDC is currency0, points is currency1: points raw per USDC raw = `1e18 / usdcPerWholePoint`. A cheaper pool has a larger sqrt price.

`tooCheap` is true when the sqrt price is on the cheap side of that limit. Equal is not too cheap. `usdcPerWholePoint == 0` is not too cheap.

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {FullMath} from "@uniswap/v4-core/src/libraries/FullMath.sol";

library Floor {
    error QuoteUnavailable();

    uint256 internal constant POINT = 1e18;
    uint256 internal constant ONE_USDC = 1_000_000;

    function usdcPerWholePoint(uint256 usdcHeld, uint256 pointsAlive, uint256 pointsPerUsdc)
        internal
        pure
        returns (uint256)
    {
        if (pointsAlive == 0 && usdcHeld == 0) {
            if (pointsPerUsdc == 0) revert QuoteUnavailable();
            return (ONE_USDC + pointsPerUsdc - 1) / pointsPerUsdc;
        }
        if (pointsAlive == 0) revert QuoteUnavailable();
        return usdcHeld / pointsAlive;
    }

    function sqrtPriceX96(uint256 amount1, uint256 amount0) internal pure returns (uint160) {
        uint256 ratioX192 = FullMath.mulDiv(amount1, uint256(1) << 192, amount0);
        return uint160(_sqrt(ratioX192));
    }

    function tooCheap(bool pointsIsCurrency0, uint160 sqrtPrice, uint256 usdcPerPoint) internal pure returns (bool) {
        if (usdcPerPoint == 0) return false;
        if (pointsIsCurrency0) {
            return sqrtPrice < sqrtPriceX96(usdcPerPoint, POINT);
        }
        return sqrtPrice > sqrtPriceX96(POINT, usdcPerPoint);
    }

    function _sqrt(uint256 x) private pure returns (uint256 y) {
        if (x == 0) return 0;
        uint256 z = (x + 1) / 2;
        y = x;
        while (z < y) {
            y = z;
            z = (x / z + z) / 2;
        }
    }
}
```

If the `FullMath` import path differs, open `lib/v4-core/src/libraries/FullMath.sol` and fix the import. Do not reimplement `mulDiv`.

Tests in `test/Floor.t.sol`:

- Empty peg: `usdcPerWholePoint(0, 0, 100) == 10000`.
- Live book: `usdcPerWholePoint(10_000_000, 950, 100) == 10526`.
- `usdcPerWholePoint(1, 0, 100)` reverts.
- Let `limit = Floor.sqrtPriceX96(10000, 1e18)`. `tooCheap(true, limit, 10000)` is false. `tooCheap(true, limit - 1, 10000)` is true.
- Let `cap = Floor.sqrtPriceX96(1e18, 10000)`. `tooCheap(false, cap, 10000)` is false. `tooCheap(false, cap + 1, 10000)` is true.
- `tooCheap(true, limit, 0)` is false.

```bash
forge test --match-contract FloorTest -vv
git add contracts/ardorware/src/Floor.sol contracts/ardorware/test/Floor.t.sol
git commit -m "add the pot price floor"
```

---

### Task 7: Hook miner and pool actor

**Files:**
- Create: `contracts/ardorware/test/HookMiner.sol`
- Create: `contracts/ardorware/test/PoolActor.sol`

Read these installed files before writing `PoolActor`. Use their types.

- `lib/v4-core/src/interfaces/IPoolManager.sol`
- `lib/v4-core/src/interfaces/callback/IUnlockCallback.sol`
- `lib/v4-core/src/types/PoolKey.sol`
- `lib/v4-core/src/types/PoolOperation.sol`
- `lib/v4-core/src/types/BalanceDelta.sol`
- `lib/v4-core/src/types/Currency.sol`

`PoolManager.swap` and `modifyLiquidity` are `onlyWhenUnlocked`. The actor calls `poolManager.unlock`, and the manager calls `unlockCallback` on the actor. Inside the callback the actor calls `swap` or `modifyLiquidity`, then settles both currencies.

Settlement, caller-relative, for each currency in the delta:

- Negative amount: the actor owes the pool. `sync(currency)`, `ERC20.transfer` that amount to the pool manager, `settle()`.
- Positive amount: the pool owes the actor. `take(currency, address(this), amount)`.
- Zero: do nothing.

`PoolActor` is the customer or the provider. Its own address is what the hook sees as `sender`, because it is the address that calls `PoolManager.swap`. Do not route through a second router.

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {IPoolManager} from "@uniswap/v4-core/src/interfaces/IPoolManager.sol";
import {IUnlockCallback} from "@uniswap/v4-core/src/interfaces/callback/IUnlockCallback.sol";
import {PoolKey} from "@uniswap/v4-core/src/types/PoolKey.sol";
import {BalanceDelta} from "@uniswap/v4-core/src/types/BalanceDelta.sol";
import {Currency, CurrencyLibrary} from "@uniswap/v4-core/src/types/Currency.sol";
import {ModifyLiquidityParams, SwapParams} from "@uniswap/v4-core/src/types/PoolOperation.sol";
import {IERC20} from "forge-std/interfaces/IERC20.sol";

contract PoolActor is IUnlockCallback {
    using CurrencyLibrary for Currency;

    IPoolManager public immutable manager;

    constructor(IPoolManager manager_) {
        manager = manager_;
    }

    function swap(PoolKey calldata key, SwapParams calldata params) external returns (BalanceDelta delta) {
        bytes memory result = manager.unlock(abi.encode(uint8(1), abi.encode(key, params)));
        delta = abi.decode(result, (BalanceDelta));
    }

    function modify(PoolKey calldata key, ModifyLiquidityParams calldata params) external returns (BalanceDelta delta) {
        bytes memory result = manager.unlock(abi.encode(uint8(2), abi.encode(key, params)));
        delta = abi.decode(result, (BalanceDelta));
    }

    function unlockCallback(bytes calldata data) external returns (bytes memory) {
        require(msg.sender == address(manager), "not manager");
        (uint8 action, bytes memory args) = abi.decode(data, (uint8, bytes));
        if (action == 1) {
            (PoolKey memory key, SwapParams memory params) = abi.decode(args, (PoolKey, SwapParams));
            BalanceDelta delta = manager.swap(key, params, "");
            _settle(key, delta);
            return abi.encode(delta);
        }
        (PoolKey memory key, ModifyLiquidityParams memory params) = abi.decode(args, (PoolKey, ModifyLiquidityParams));
        (BalanceDelta delta,) = manager.modifyLiquidity(key, params, "");
        _settle(key, delta);
        return abi.encode(delta);
    }

    function _settle(PoolKey memory key, BalanceDelta delta) internal {
        _one(key.currency0, delta.amount0());
        _one(key.currency1, delta.amount1());
    }

    function _one(Currency currency, int128 amount) internal {
        if (amount < 0) {
            manager.sync(currency);
            IERC20(Currency.unwrap(currency)).transfer(address(manager), uint256(uint128(-amount)));
            manager.settle();
        } else if (amount > 0) {
            manager.take(currency, address(this), uint256(uint128(amount)));
        }
    }
}
```

If `ModifyLiquidityParams` or `SwapParams` live in a different file, fix the import. If `delta.amount0()` is not a method, use the installed `BalanceDeltaLibrary`. If `modifyLiquidity` returns one value, decode one value.

Hook miner. Tests deploy with `new RewardHook{salt: salt}(...)` from the test contract. The miner deployer is `address(this)` of the test, not the canonical CREATE2 factory.

```solidity
// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Hooks} from "@uniswap/v4-core/src/libraries/Hooks.sol";

library HookMiner {
    uint160 internal constant FLAG_MASK = Hooks.ALL_HOOK_MASK;
    uint256 internal constant MAX_LOOP = 160_444;

    function find(address deployer, uint160 flags, bytes memory creationCode, bytes memory constructorArgs)
        internal
        view
        returns (address hookAddress, bytes32 salt)
    {
        bytes memory packed = abi.encodePacked(creationCode, constructorArgs);
        bytes32 initHash = keccak256(packed);
        for (uint256 i = 0; i < MAX_LOOP; i++) {
            salt = bytes32(i);
            hookAddress = address(uint160(uint256(keccak256(abi.encodePacked(bytes1(0xff), deployer, salt, initHash)))));
            if (uint160(hookAddress) & FLAG_MASK == flags && hookAddress.code.length == 0) return (hookAddress, salt);
        }
        revert("HookMiner: no salt");
    }
}
```

If `Hooks.ALL_HOOK_MASK` has another name, use the mask in that file that covers the permission bits and no other bits.

No test in this task. Commit the helpers.

```bash
git add contracts/ardorware/test/HookMiner.sol contracts/ardorware/test/PoolActor.sol
git commit -m "add the pool actor and hook miner"
```

---

### Task 8: Reward hook

**Files:**
- Create: `contracts/ardorware/src/RewardHook.sol`
- Create: `contracts/ardorware/test/RewardHook.t.sol`

**Interfaces:**
- Consumes: `Floor`, `Pot.transferLots`, `Pot.setHook`, `PointsToken.setResale`, `PoolActor`, `HookMiner`, `PoolManager`.
- Produces: one hook at a mined address. Permissions are exactly the callbacks below. No return-delta permission.

#### Read the installed hook surface first

Open, in this order:

1. `lib/v4-periphery/src/utils/BaseHook.sol`
2. `lib/v4-core/src/interfaces/IHooks.sol`
3. `lib/v4-core/src/libraries/Hooks.sol`
4. `lib/v4-core/src/PoolManager.sol` constructor and `initialize`

`BaseHook` validates the address in its constructor. Deploy only through the miner. Inherit `BaseHook`. Put the checks in the override the base class actually declares (`_beforeSwap`, `_beforeInitialize`, and so on). If a name in this task does not exist, move the same body to the installed name. Do not drop a check.

On current v4, `PoolManager` calls the `Hooks` library, and the library passes `msg.sender` into the hook. That `msg.sender` is the `PoolActor`, because the actor calls `swap` and `modifyLiquidity` from `unlockCallback`. Use that argument as `sender`. If an installed callback has no sender, stop and report it. Do not use `tx.origin`.

Permissions to turn on, and no others:

- before initialize
- before add liquidity
- after add liquidity
- before remove liquidity
- after remove liquidity
- before swap
- after swap

All four return-delta flags stay off. `getHookPermissions` must match. Mine with the OR of the matching `Hooks.*_FLAG` constants. If `validateHookAddress` reverts, the flags and the permission struct disagree. Fix the mismatch. Do not delete a callback to make the address easier.

If the installed core folded add and remove into `beforeModifyLiquidity` / `afterModifyLiquidity`, one callback handles both. `params.liquidityDelta > 0` is an add. `params.liquidityDelta < 0` is a remove. The flags that the library requires for that dispatch are the ones you mine.

#### Hook behavior

Constructor arguments, in this order: `IPoolManager`, `Pot`, `PointsToken`, `address provider`.

Store the `PoolKey` on the first initialize. A second key reverts.

`beforeInitialize`:

- Currencies are exactly the points token and `pot.usdc()`, in either order.
- `Floor.tooCheap` is false for `sqrtPriceX96`.
- If `sender` exists, `sender == provider`.

`beforeAddLiquidity`:

- `points.resaleOpen()` is true, otherwise revert `ResaleClosed`.
- `sender == provider`, otherwise revert `NotProvider`.
- The worse edge of the range is not below the floor. Points as currency0: the worse edge is `tickLower`. Points as currency1: the worse edge is `tickUpper`. Compare `TickMath.getSqrtPriceAtTick` through `Floor.tooCheap`.

`afterAddLiquidity` and `afterRemoveLiquidity`:

- Return a zero hook delta. Do not take tokens from the hook.
- Let `pointsDelta` be `delta.amount0()` when points are currency0, otherwise `delta.amount1()`.
- The delta is caller-relative. Negative means the caller paid points to the pool. Positive means the caller received points.
- If the raw absolute amount is not divisible by `1e18`, revert `FractionalPoints(raw)`.
- Whole points: `raw / 1e18`. Zero is a no-op.
- Paid by the caller: `pot.transferLots(caller, poolManager, whole)`.
- Received by the caller: `pot.transferLots(poolManager, caller, whole)`.
- `beforeRemoveLiquidity` also requires `sender == provider`.

`beforeSwap`:

- Resale is open.
- `isCustomer(sender)`, otherwise revert `SwapperNotCustomer(sender)`.
- Return `(selector, BeforeSwapDeltaLibrary.ZERO_DELTA, 0)`. The `0` fee override leaves the pool fee at `0`.

`afterSwap`:

- Read the new sqrt price with the installed state reader. Prefer `@uniswap/v4-periphery/src/libraries/StateLibrary.sol` `getSlot0`. If that return tuple differs, use the sqrt price it returns. Do not store a price of your own.
- If `Floor.tooCheap` for that price, revert `BelowPotRate(sqrtPrice, floorSqrt)`.
- Move lots with the same caller-relative rule as liquidity. `caller` is `sender`.

`setCustomer(address,bool)` and `isCustomer(address)` are provider-only for the write. No `depositResale`.

The hook never calls `usdc.transfer`, `pot.mint`, `pot.burn`, `pot.sweep`, or `poolManager.initialize`.

```solidity
error ResaleClosed();
error NotProvider(address caller);
error SwapperNotCustomer(address sender);
error BelowPotRate(uint160 sqrtPriceX96, uint160 floorSqrtPriceX96);
error FractionalPoints(uint256 raw);
error WrongPair();
error WrongPool();
```

`floorSqrtPriceX96` is the limit `Floor.sqrtPriceX96` already computed inside `tooCheap`. For the error, compute it the same way and pass it. Do not recompute a second formula.

#### Test setup

`RewardHook.t.sol` deploys:

```solidity
manager = new PoolManager(address(this));
provider = new PoolActor(manager);
customer = new PoolActor(manager);
stranger = new PoolActor(manager);
other = address(0x07EE4);
```

Then USDC, points, splitter, pot, with `provider` stored as `address(provider)` and the clerk as `address(this)`. Wire `setPot`. Mine and deploy the hook with deployer `address(this)`:

```solidity
bytes memory args = abi.encode(manager, pot, points, address(provider));
(address predicted, bytes32 salt) = HookMiner.find(address(this), flags, type(RewardHook).creationCode, args);
RewardHook hook = new RewardHook{salt: salt}(manager, pot, points, address(provider));
assertEq(address(hook), predicted);
```

`flags` is the OR of the permission flags, computed in the test the same way as in the hook. Expose `RewardHook.permissions()` that returns the `uint160` the constructor was mined for, and assert `uint160(address(hook)) & Hooks.ALL_HOOK_MASK == hook.permissions()`.

Prank `address(provider)` for `pot.setHook`, `points.setResale(true, address(hook), address(manager))`, and `hook.setCustomer(address(customer), true)`.

Sort currencies with `uint160(address) < uint160(other)`.

```solidity
PoolKey memory key = PoolKey({
    currency0: Currency.wrap(lower),
    currency1: Currency.wrap(upper),
    fee: 0,
    tickSpacing: 60,
    hooks: IHooks(address(hook))
});
```

If `initialize` rejects fee `0`, stop and report the revert. Do not switch on a dynamic fee.

Floor tick placement. `points0` means `Currency.unwrap(key.currency0) == address(points)`.

```solidity
uint256 per = Floor.usdcPerWholePoint(pot.usdcHeld(), pot.pointsAlive(), pot.pointsPerUsdc());
uint160 limit = points0 ? Floor.sqrtPriceX96(per, 1e18) : Floor.sqrtPriceX96(1e18, per);
int24 tick = TickMath.getTickAtSqrtPrice(limit);
```

Snap onto spacing `60`:

```solidity
function _alignDown(int24 tick, int24 spacing) internal pure returns (int24) {
    int24 rem = tick % spacing;
    if (rem == 0) return tick;
    if (tick >= 0) return tick - rem;
    return tick - rem - spacing;
}

function _alignUp(int24 tick, int24 spacing) internal pure returns (int24) {
    int24 down = _alignDown(tick, spacing);
    return down == tick ? tick : down + spacing;
}
```

When `points0` is true, higher prices are better. Cheap edge is the lower tick.

- If `TickMath.getSqrtPriceAtTick(tick) < limit`, increment `tick` until it is not.
- `tickLower = _alignUp(tick, 60)`.
- `initTick = tickLower + 60`.
- `tickUpper = tickLower + 60 * 20`.

When `points0` is false, higher prices are worse. Cheap edge is the upper tick.

- If `TickMath.getSqrtPriceAtTick(tick) > limit`, decrement `tick` until it is not.
- `tickUpper = _alignDown(tick, 60)`.
- `initTick = tickUpper - 60`.
- `tickLower = tickUpper - 60 * 20`.

Assert `tickLower < initTick && initTick < tickUpper`. Assert `Floor.tooCheap(points0, TickMath.getSqrtPriceAtTick(initTick), per)` is false. Assert the cheap edge is not too cheap before any expiry.

Initialize from the provider actor. `initialize` is not unlocked, so the actor does not need a wrapper if the provider address itself calls it. The provider is a contract. Add `PoolActor.initialize(PoolKey, uint160)` that calls `manager.initialize`. Call `provider.initialize(key, TickMath.getSqrtPriceAtTick(initTick))`.

Fund the book before initialize, so the floor used for the tick is the funded floor:

- `_pay(address(provider), ..., rebate 1_000_000)` gives the provider 100 points and puts `1_000_000` USDC in the pot.
- `_pay(address(customer), ..., rebate 1_000_000)` gives the customer 100 points.
- `_pay(other, ..., rebate 2_000_000)` gives `other` 200 points, after `setExpirySeconds(1)` so this lot can be expired later. Set the expiry back to 30 days before the provider and customer mints.
- Pot is then `4_000_000` USDC and `400` points. Per point is `10000`. The empty-peg floor matches, which keeps the tick math on the peg.

Mint extra USDC to `address(provider)` for the USDC side of the position. This mint is `usdc.mint`, not a rebate. Record `usdc.balanceOf(address(pot))` and assert it is unchanged after every liquidity change and every swap.

Find liquidity. Import `LiquidityAmounts` from `lib/v4-periphery`. If the path differs, use the file you find. Do not paste a second formula while the import works.

Loop `whole` from `20` to `80`. Ask the library for liquidity that targets `whole * 1e18` of the points token inside `[tickLower, initSqrt, tickUpper]`. Then ask it for the amounts that liquidity actually produces. Use the first `whole` whose points amount is nonzero, divisible by `1e18`, and `<= 80e18`. Mint that many raw points' worth is already in the provider's 100 point balance. Also need the USDC amount: `usdc.mint(address(provider), usdcAmount)`.

If none of the 60 targets divide evenly, stop and report the amounts. Do not weaken `FractionalPoints`.

#### Tests

1. `test_nonProviderCannotAdd` — `customer.modify` with `liquidityDelta > 0` reverts `NotProvider`. Pot USDC unchanged.
2. `test_providerAddsLiquidity` — provider modify succeeds. `pot.livePoints(address(provider))` dropped by `pointsRaw / 1e18`. `pot.livePoints(address(manager))` rose by the same. `points.balanceOf(address(manager))` equals that times `1e18`. `pot.usdcHeld()` and `usdc.balanceOf(address(pot))` are unchanged.
3. `test_strangerSwapReverts` — fund `stranger` with a 10 point mint. `stranger.swap` reverts `SwapperNotCustomer`. Balances unchanged.
4. `test_customerSellsOnePoint` — exact input of `1e18` points. `zeroForOne` is true when points are currency0, otherwise false. `amountSpecified = -int256(1e18)`. Price limit is `TickMath.MIN_SQRT_PRICE + 1` when `zeroForOne`, otherwise `TickMath.MAX_SQRT_PRICE - 1`. Assert the points component of the returned delta is `-1e18`. Customer live points drop by 1. Pool manager live points rise by 1. Customer token balance drops by `1e18`. Pot USDC balance is unchanged. Customer USDC balance rose.
5. `test_customerBuysOnePoint` — opposite `zeroForOne`, `amountSpecified = int256(1e18)` (exact output of one point). Mint the customer a generous USDC balance first (`10_000_000`). Assert the points component is `+1e18`. Lots move from the pool manager back toward the customer. Pot USDC unchanged.
6. `test_expiryRaisesTheFloorAndBlocksTheCheapSwap` — warp past `other`'s 1 second expiry and `settleExpired(other)`. `usdcPerWholePoint` is now `20000` (`4_000_000 / 200`). Assert the cheap tick is now `tooCheap`. Customer sells `50e18` points toward the far limit. The swap reverts `BelowPotRate`. Pot USDC, customer points, and pool-manager points are unchanged.
7. `test_providerRemovesLiquidity` — run this on a fresh add, before the sell tests, or in its own function that adds and removes without swapping. Full removal (`liquidityDelta` negative the amount added) returns the same whole points to the provider. Pot USDC unchanged.
8. `test_resaleClosedBlocksSwap` — provider calls `setResale(false, hook, manager)`. Customer sell reverts `ResaleClosed`.

Assert delta signs in tests 4 and 5. If a sign is backwards, the lot assertion fails. Fix the direction in the hook to match "negative means the caller paid points". Do not remove the assertion.

`forge test` from `contracts/ardorware` passes with no RPC and no fork.

```bash
forge test -vv
git add contracts/ardorware/src/RewardHook.sol contracts/ardorware/test/RewardHook.t.sol contracts/ardorware/test/PoolActor.sol
git commit -m "add the v4 resale hook"
```

---

### Task 9: Deploy script and README

**Files:**
- Create: `contracts/ardorware/script/Deploy.s.sol`
- Create: `contracts/ardorware/README.md`
- Delete the stock Foundry README if it is still the Counter template.

The script deploys `TestUSDC`, `PointsToken`, `Splitter`, and `Pot`, wires both `setPot` calls, and logs the four addresses. Constructor arguments: provider and clerk from `vm.envAddress`, `pointsPerUsdc` `100`, expiry `7 days`.

It deploys `RewardHook` only when `vm.envOr("DEPLOY_HOOK", false)` is true. Mining deployer is the broadcaster, `vm.addr(vm.envUint("PRIVATE_KEY"))`, because `vm.startBroadcast` deploys from that account. `new RewardHook{salt: salt}` runs after `startBroadcast`. Require the deployed address equals the mined address. Log it. Do not initialize a pool in the script.

`README.md` in about 40 lines:

- What the four contracts are.
- The pot is not the pool. Fee `0`. Floor is atomic USDC per whole point.
- `forge test` from this directory. No RPC.
- Tollgate calls `account`, `mint`, and `quote`.
- `DEPLOY_HOOK=1 forge script script/Deploy.s.sol` needs `PRIVATE_KEY`, `PROVIDER`, and `CLERK`.

```bash
forge test -vv
git add contracts/ardorware/script/Deploy.s.sol contracts/ardorware/README.md
git commit -m "add the ardorware deploy script"
```

---

## Done

`forge test` in `contracts/ardorware` passes with no RPC.

A 1 USDC payment with a `100_000` rebate leaves the provider able to withdraw `900_000`, the pot holding `100_000`, and the payer with `10` points.

A customer on the allowlist can sell points into the provider's position. The pot's USDC balance does not change. After another holder's points expire, a swap that would clear below the new pot rate reverts.

Commits exist for the splitter, the token, the pot, lot moves, the floor, and the hook. They are not one squashed commit.

## Do not build

- A hook that returns a custom swap delta and skips the curve.
- A hook that pays sellers from its own USDC or from the pot.
- A dynamic fee that tracks the pot.
- Liquidity, a swap, or `initialize` below the floor.
- `settleExpired` on the pool manager.
- ENS, Bloxchain, Hedera, or a change to tollgate.
