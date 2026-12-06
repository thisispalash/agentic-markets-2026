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
        // usdcHeld is the liability, not the pot's token balance. Seeded rebate USDC
        // sits on the hook, so the balance check applies only while no hook is set.
        if (hook == address(0)) {
            uint256 balance = usdc.balanceOf(address(this));
            if (balance < usdcHeld + rebateUsdc) revert MintExceedsBacking(pointsOut, usdcHeld);
        }
        uint256 heldAfter = usdcHeld + rebateUsdc;
        uint256 aliveAfter = pointsAlive + pointsOut;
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
        _harvest(payer);
        if (points == 0) revert ZeroAmount();
        uint256 have = livePoints(payer);
        if (have < points) revert InsufficientLivePoints(payer, have, points);
        if (pointsAlive == 0 || usdcHeld == 0) revert ZeroAmount();
        uint256 liability = points * usdcHeld / pointsAlive;
        (uint256[] memory amounts, uint64[] memory expiries, uint256 count) = _take(payer, points);
        amounts;
        expiries;
        count;
        pointsAlive -= points;
        usdcHeld -= liability;
        burnedId[paymentId] = true;
        pointsToken.burn(payer, points * 1e18);
        emit Burned(paymentId, payer, points, liability);
    }

    /// @notice Clears expired lots for payer. Same body as settleExpired, and it does not
    /// refuse the pool manager. Those lots have to be able to expire or pointsAlive sticks.
    function harvest(address payer) external {
        _harvest(payer);
    }

    function settleExpired(address payer) external {
        address inventory = pointsToken.poolManager();
        if (inventory != address(0) && payer == inventory) revert PoolInventory(payer);
        _harvest(payer);
    }

    function sweep() external {
        if (pointsAlive != 0) revert SweepWhilePointsAlive(pointsAlive);
        // Seeded rebate USDC is in the pool, not here. Move only tokens the pot holds.
        uint256 amount = usdc.balanceOf(address(this));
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

    function transferLots(address from, address to, uint256 points) external {
        if (msg.sender != hook || hook == address(0)) revert NotHook(msg.sender);
        if (!pointsToken.resaleOpen()) revert NotHook(msg.sender);
        if (from == address(0) || to == address(0) || from == to || points == 0) revert ZeroAmount();
        _harvest(from);
        (uint256[] memory amounts, uint64[] memory expiries, uint256 count) = _take(from, points);
        for (uint256 i = 0; i < count; i++) {
            lots[to].push(Lot({remaining: amounts[i], expiresAt: expiries[i]}));
        }
    }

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

    function _harvest(address payer) internal {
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
        // Burning the pool manager's token balance would break the pool, because that
        // balance is the position. Drop the lots and leave the tokens only in that case.
        // Every other payer burns tokens and lots together.
        if (payer != pointsToken.poolManager()) {
            pointsToken.burn(payer, cleared * 1e18);
        }
        emit Expired(payer, cleared);
    }

    function _ceil(uint256 n, uint256 d) internal pure returns (uint256) {
        if (n == 0) return 0;
        return (n - 1) / d + 1;
    }
}
