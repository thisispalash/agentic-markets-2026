// SPDX-License-Identifier: MIT
pragma solidity 0.8.26;

import {Script} from "forge-std/Script.sol";
import {console2} from "forge-std/console2.sol";
import {IPoolManager} from "@uniswap/v4-core/src/interfaces/IPoolManager.sol";
import {Hooks} from "@uniswap/v4-core/src/libraries/Hooks.sol";
import {PointsToken} from "../src/PointsToken.sol";
import {Pot} from "../src/Pot.sol";
import {RewardHook} from "../src/RewardHook.sol";
import {Splitter} from "../src/Splitter.sol";
import {TestUSDC} from "../src/TestUSDC.sol";
import {HookMiner} from "../test/HookMiner.sol";

contract DeployScript is Script {
    function run() external {
        uint256 privateKey = vm.envUint("PRIVATE_KEY");
        address provider = vm.envAddress("PROVIDER");
        address clerk = vm.envAddress("CLERK");
        bool deployHook = vm.envOr("DEPLOY_HOOK", false);
        string memory tokenName = vm.envString("TOKEN_NAME");
        string memory tokenSymbol = vm.envString("TOKEN_SYMBOL");
        uint64 expiry = uint64(vm.envUint("EXPIRY_SECONDS"));
        address broadcaster = vm.addr(privateKey);

        vm.startBroadcast(privateKey);
        TestUSDC usdc = new TestUSDC();
        PointsToken points = new PointsToken(provider, tokenName, tokenSymbol);
        Splitter splitter = new Splitter(usdc, provider, clerk);
        Pot pot = new Pot(usdc, points, splitter, provider, clerk, 100, expiry);
        splitter.setPot(address(pot));
        points.setPot(address(pot));

        if (deployHook) {
            IPoolManager manager = IPoolManager(vm.envAddress("POOL_MANAGER"));
            bool poolOpen = vm.envBool("POOL_OPEN");
            uint160 flags = Hooks.BEFORE_INITIALIZE_FLAG | Hooks.BEFORE_ADD_LIQUIDITY_FLAG
                | Hooks.AFTER_ADD_LIQUIDITY_FLAG | Hooks.BEFORE_REMOVE_LIQUIDITY_FLAG | Hooks.AFTER_REMOVE_LIQUIDITY_FLAG
                | Hooks.BEFORE_SWAP_FLAG | Hooks.AFTER_SWAP_FLAG;
            bytes memory args = abi.encode(manager, pot, points, provider);
            (address predicted, bytes32 salt) =
                HookMiner.find(broadcaster, flags, type(RewardHook).creationCode, args);
            RewardHook hook = new RewardHook{salt: salt}(manager, pot, points, provider);
            require(address(hook) == predicted, "hook address mismatch");
            pot.setHook(address(hook));
            points.setResale(true, address(hook), address(manager));
            hook.setClerk(clerk);
            hook.setPoolOpen(poolOpen);
            console2.log("RewardHook", address(hook));
        }
        vm.stopBroadcast();

        console2.log("TestUSDC", address(usdc));
        console2.log("PointsToken", address(points));
        console2.log("Splitter", address(splitter));
        console2.log("Pot", address(pot));
    }
}
