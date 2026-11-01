// SPDX-License-Identifier: GPL-3.0-or-later
pragma solidity 0.8.28;

import {CCMETypes as Types} from "../src/CCMETypes.sol";
import {DispatPlanner} from "../src/DispatPlanner.sol";
import {DispatExecution as Execution} from "../src/DispatExecution.sol";
import {DispatTaskGraph as TaskGraph} from "../src/DispatTaskGraph.sol";
import {CCMEHistory as History} from "../src/CCMEHistory.sol";

interface GitHubPolicyVm {
    function warp(uint256 timestamp) external;
}

contract GitHubPolicyActor {
    function callExecution(Execution execution, bytes calldata callData) external returns (bool, bytes memory) {
        return address(execution).call(callData);
    }
}

contract GitHubPolicyTest {
    GitHubPolicyVm private constant vm = GitHubPolicyVm(address(uint160(uint256(keccak256("hevm cheat code")))));
    Execution private execution;
    GitHubPolicyActor private github;
    GitHubPolicyActor private worker;

    function setUp() public {
        vm.warp(1000);
        execution = new Execution(new DispatPlanner());
        github = new GitHubPolicyActor();
        worker = new GitHubPolicyActor();
        _actorSuccess(github, abi.encodeCall(execution.registerCapacity, (uint16(1))));
        _actorSuccess(worker, abi.encodeCall(execution.registerCapacity, (uint16(1))));
    }

    function testAllModesReserveFirstChanceForGitHubThenAllowFallbackAtCutoff() public {
        for (uint8 modeIndex; modeIndex < 3; ++modeIndex) {
            Execution.Start memory request = _request(Execution.Mode(modeIndex), bytes32(uint256(modeIndex) + 1));
            Execution.RunPolicy memory policy = _policy();
            uint256 runId = execution.startWithPolicy(request, policy);
            bytes memory claimData = _claimData(runId, 0, request);
            _actorReverts(worker, claimData, Execution.GithubPriority.selector);
            require(execution.activeClaims(address(worker)) == 0, "priority rejection reserved capacity");
            vm.warp(policy.githubPriorityUntil - 1);
            _actorReverts(worker, claimData, Execution.GithubPriority.selector);
            vm.warp(policy.githubPriorityUntil);
            uint8 attempt = abi.decode(_actorSuccess(worker, claimData), (uint8));
            require(attempt == 1 && execution.getTask(runId, 0).executor == address(worker), "fallback not admitted");
            _acceptActorResult(worker, runId, 0, attempt, Execution.Outcome.Success);
            execution.cancel(runId);
            execution.finish(runId);
        }
    }

    function testAllModesGitHubBuildsAndPublishesButOnlyOrchestratorRecords() public {
        for (uint8 modeIndex; modeIndex < 3; ++modeIndex) {
            Execution.Start memory request = _request(Execution.Mode(modeIndex), bytes32(uint256(modeIndex) + 1));
            uint256 runId = execution.startWithPolicy(request, _policy());
            uint8 attempt = abi.decode(_actorSuccess(github, _claimData(runId, 0, request)), (uint8));
            _acceptActorResult(github, runId, 0, attempt, Execution.Outcome.Success);
            bytes memory publishData = _claimData(runId, 1, request);
            _executionReverts(publishData, Execution.Unauthorized.selector);
            _actorReverts(worker, publishData, Execution.Unauthorized.selector);
            attempt = abi.decode(_actorSuccess(github, publishData), (uint8));
            _actorReverts(
                github,
                abi.encodeCall(execution.acceptResult, (runId, uint16(1), attempt, bytes32("output"))),
                Execution.Unauthorized.selector
            );
            _acceptActorResult(github, runId, 1, attempt, Execution.Outcome.Success);
            require(execution.activeClaims(address(github)) == 0, "publication consumed command capacity");
            bytes memory recordData = _claimData(runId, 2, request);
            _actorReverts(github, recordData, Execution.Unauthorized.selector);
            _actorReverts(worker, recordData, Execution.Unauthorized.selector);
            (bool isSuccessful, bytes memory result) = address(execution).call(recordData);
            require(isSuccessful, "orchestrator could not record");
            attempt = abi.decode(result, (uint8));
            execution.proposeResult(runId, 2, attempt, Execution.Outcome.Success, "record");
            execution.acceptResult(runId, 2, attempt, "record");
            execution.finish(runId);
        }
    }

    function testPublisherRestrictionCanBeDisabledWithoutRemovingFirstNodePriority() public {
        Execution.Start memory request = _request(Execution.Mode.Hybrid, "optional");
        Execution.RunPolicy memory policy = _policy();
        policy.githubPublishOnly = false;
        uint256 runId = execution.startWithPolicy(request, policy);
        _actorReverts(worker, _claimData(runId, 0, request), Execution.GithubPriority.selector);
        uint8 attempt = abi.decode(_actorSuccess(github, _claimData(runId, 0, request)), (uint8));
        _acceptActorResult(github, runId, 0, attempt, Execution.Outcome.Success);
        _actorReverts(github, _claimData(runId, 1, request), Execution.Unauthorized.selector);
        require(execution.claimInterpreted(runId, 1, request.tasks[1]) == 1, "default publisher changed");
    }

    function testLegacyStartHasNoPriorityOrPublicationRestriction() public {
        Execution.Start memory request = _request(Execution.Mode.Compilation, "legacy");
        uint256 runId = execution.start(request);
        Execution.RunPolicy memory policy = execution.getRunPolicy(runId);
        require(
            policy.githubNode == address(0) && policy.githubPriorityUntil == 0 && !policy.githubPublishOnly
                && policy.openSourceMetadataHash == bytes32(0),
            "legacy run inherited policy"
        );
        uint8 attempt = abi.decode(_actorSuccess(worker, _claimData(runId, 0, request)), (uint8));
        _acceptActorResult(worker, runId, 0, attempt, Execution.Outcome.Success);
        _actorReverts(github, _claimData(runId, 1, request), Execution.Unauthorized.selector);
        require(execution.claimCompiled(runId, 1) == 1, "legacy publisher changed");
    }

    function testPreparedRunPinsPolicyWithoutChangingSemanticCommitments() public {
        Execution.Start memory request = _request(Execution.Mode.Interpretation, "prepared-policy");
        History.State memory history = this.analyzeHistory(request.snapshot);
        Execution.RunPolicy memory policy = _policy();
        uint256 runId = execution.startPreparedWithPolicy(request, history, policy);
        require(
            execution.getRun(runId).inputHash == keccak256(abi.encode(request.snapshot, history)),
            "policy changed normalized input hash"
        );
        require(
            keccak256(abi.encode(execution.getRunPolicy(runId))) == keccak256(abi.encode(policy)), "policy not pinned"
        );
        _actorReverts(worker, _claimData(runId, 0, request), Execution.GithubPriority.selector);
        request.repositories[0] = "prepared-legacy";
        uint256 legacyRun = execution.startPrepared(request, history);
        require(
            execution.getRun(legacyRun).planHash == execution.getRun(runId).planHash
                && execution.getRun(legacyRun).graphHash == execution.getRun(runId).graphHash,
            "policy changed plan or graph"
        );
        _actorSuccess(worker, _claimData(legacyRun, 0, request));
        require(execution.getRunPolicy(legacyRun).githubNode == address(0), "prepared legacy inherited policy");
    }

    function testInvalidPolicyRollsBackRunAndRepositoryAdmission() public {
        Execution.Start memory request = _request(Execution.Mode.Compilation, "invalid");
        Execution.RunPolicy memory policy = _policy();
        policy.githubNode = address(123);
        _executionReverts(
            abi.encodeCall(execution.startWithPolicy, (request, policy)), Execution.InvalidRunPolicy.selector
        );
        policy = _policy();
        policy.githubNode = address(0);
        _executionReverts(
            abi.encodeCall(execution.startWithPolicy, (request, policy)), Execution.InvalidRunPolicy.selector
        );
        policy.githubPublishOnly = false;
        _executionReverts(
            abi.encodeCall(execution.startWithPolicy, (request, policy)), Execution.InvalidRunPolicy.selector
        );
        policy = _policy();
        policy.githubPriorityUntil = uint64(block.timestamp);
        _executionReverts(
            abi.encodeCall(execution.startWithPolicy, (request, policy)), Execution.InvalidRunPolicy.selector
        );
        policy.githubPriorityUntil -= 1;
        _executionReverts(
            abi.encodeCall(execution.startWithPolicy, (request, policy)), Execution.InvalidRunPolicy.selector
        );
        require(execution.runCount() == 0 && execution.repositoryRun("invalid") == 0, "invalid policy leaked run");
        require(execution.startWithPolicy(request, _policy()) == 1, "invalid policy retained repository lock");
    }

    function testPolicyStartRemainsOrchestratorOnly() public {
        Execution.Start memory request = _request(Execution.Mode.Compilation, "unauthorized");
        Execution.RunPolicy memory policy = _policy();
        _actorReverts(
            github, abi.encodeCall(execution.startWithPolicy, (request, policy)), Execution.Unauthorized.selector
        );
        History.State memory history = this.analyzeHistory(request.snapshot);
        _actorReverts(
            worker,
            abi.encodeCall(execution.startPreparedWithPolicy, (request, history, policy)),
            Execution.Unauthorized.selector
        );
        require(execution.runCount() == 0, "worker started a release");
        _executionReverts(abi.encodeCall(execution.getRunPolicy, (uint256(0))), Execution.InvalidRun.selector);
    }

    function testGitHubPriorityDoesNotBypassCapacityAndRemainsPinnedAcrossRetries() public {
        Execution.Start memory first = _request(Execution.Mode.Compilation, "first");
        Execution.Start memory second = _request(Execution.Mode.Hybrid, "second");
        Execution.RunPolicy memory policy = _policy();
        uint256 firstRun = execution.startWithPolicy(first, policy);
        uint256 secondRun = execution.startWithPolicy(second, policy);
        uint8 attempt = abi.decode(_actorSuccess(github, _claimData(firstRun, 0, first)), (uint8));
        _actorReverts(github, _claimData(secondRun, 0, second), Execution.CapacityExceeded.selector);
        _acceptActorResult(github, firstRun, 0, attempt, Execution.Outcome.Failure);
        execution.retryCommand(firstRun, 0);
        _actorReverts(worker, _claimData(firstRun, 0, first), Execution.GithubPriority.selector);
        vm.warp(policy.githubPriorityUntil);
        attempt = abi.decode(_actorSuccess(worker, _claimData(firstRun, 0, first)), (uint8));
        require(attempt == 2, "fallback retry lost attempt fencing");
        require(
            keccak256(abi.encode(execution.getRunPolicy(firstRun))) == keccak256(abi.encode(policy)),
            "retry changed pinned policy"
        );
    }

    function testCancellationKeepsGitHubPublicationUnknownUntilReconciled() public {
        Execution.Start memory request = _request(Execution.Mode.Hybrid, "uncertain-publish");
        uint256 runId = execution.startWithPolicy(request, _policy());
        uint8 attempt = abi.decode(_actorSuccess(github, _claimData(runId, 0, request)), (uint8));
        _acceptActorResult(github, runId, 0, attempt, Execution.Outcome.Success);
        attempt = abi.decode(_actorSuccess(github, _claimData(runId, 1, request)), (uint8));
        execution.markUnknown(runId, 1, attempt, "runner-lost");
        execution.cancel(runId);
        _executionReverts(abi.encodeCall(execution.finish, (runId)), Execution.NotReady.selector);
        _actorReverts(
            github,
            abi.encodeCall(execution.resolveUnknown, (runId, uint16(1), true, bytes32("publication-inspected"))),
            Execution.Unauthorized.selector
        );
        execution.resolveUnknown(runId, 1, true, "publication-inspected");
        _executionReverts(abi.encodeCall(execution.finish, (runId)), Execution.NotReady.selector);
        attempt = execution.claimInterpreted(runId, 2, request.tasks[2]);
        execution.proposeResult(runId, 2, attempt, Execution.Outcome.Success, "record");
        execution.acceptResult(runId, 2, attempt, "record");
        execution.finish(runId);
        require(execution.repositoryRun("uncertain-publish") == 0, "reconciled run retained lock");
    }

    function analyzeHistory(Types.Snapshot calldata snapshot) external pure returns (History.State memory) {
        return History.analyze(snapshot);
    }

    function _policy() private view returns (Execution.RunPolicy memory policy) {
        policy.githubNode = address(github);
        policy.githubPriorityUntil = uint64(block.timestamp + 300);
        policy.githubPublishOnly = true;
        policy.openSourceMetadataHash = keccak256("github:acme/core@revision;license=MIT");
    }

    function _claimData(uint256 runId, uint16 taskIndex, Execution.Start memory request)
        private
        pure
        returns (bytes memory)
    {
        bool isCompiled = request.mode == Execution.Mode.Compilation
            || (request.mode == Execution.Mode.Hybrid && request.tasks[taskIndex].kind == TaskGraph.Kind.Command);
        return isCompiled
            ? abi.encodeCall(Execution.claimCompiled, (runId, taskIndex))
            : abi.encodeCall(Execution.claimInterpreted, (runId, taskIndex, request.tasks[taskIndex]));
    }

    function _acceptActorResult(
        GitHubPolicyActor actor,
        uint256 runId,
        uint16 taskIndex,
        uint8 attempt,
        Execution.Outcome outcome
    ) private {
        _actorSuccess(
            actor, abi.encodeCall(execution.proposeResult, (runId, taskIndex, attempt, outcome, bytes32("output")))
        );
        execution.acceptResult(runId, taskIndex, attempt, "output");
    }

    function _actorSuccess(GitHubPolicyActor actor, bytes memory callData) private returns (bytes memory result) {
        (bool isSuccessful, bytes memory output) = actor.callExecution(execution, callData);
        require(isSuccessful, "actor call failed");
        return output;
    }

    function _actorReverts(GitHubPolicyActor actor, bytes memory callData, bytes4 selector) private {
        (bool isSuccessful, bytes memory reason) = actor.callExecution(execution, callData);
        require(
            !isSuccessful && keccak256(reason) == keccak256(abi.encodeWithSelector(selector)), "wrong actor rejection"
        );
    }

    function _executionReverts(bytes memory callData, bytes4 selector) private {
        (bool isSuccessful, bytes memory reason) = address(execution).call(callData);
        require(
            !isSuccessful && keccak256(reason) == keccak256(abi.encodeWithSelector(selector)),
            "wrong execution rejection"
        );
    }

    function _request(Execution.Mode mode, bytes32 repository) private view returns (Execution.Start memory request) {
        request.mode = mode;
        request.snapshot.packages = new Types.Package[](1);
        request.snapshot.packages[0] = Types.Package("core", Types.Version(0, 1, 0, 0, 0), true);
        request.snapshot.commits = new Types.Commit[](1);
        request.snapshot.commits[0] = Types.Commit("root", 0);
        request.snapshot.units = new Types.Unit[](1);
        request.snapshot.units[0].unitIndex = 1;
        request.snapshot.units[0].scope = 1;
        request.snapshot.units[0].bump = Types.Bump.Minor;
        request.tasks = new TaskGraph.Descriptor[](3);
        request.tasks[0] = TaskGraph.Descriptor(0, TaskGraph.Kind.Command, "build", 0);
        request.tasks[1] = TaskGraph.Descriptor(0, TaskGraph.Kind.Publish, "publish", 1);
        request.tasks[2] = TaskGraph.Descriptor(0, TaskGraph.Kind.Record, "record", 2);
        request.nodes = new address[](2);
        request.nodes[0] = address(github);
        request.nodes[1] = address(worker);
        request.repositories = new bytes32[](1);
        request.repositories[0] = repository;
        request.maxAttempts = 3;
    }
}
