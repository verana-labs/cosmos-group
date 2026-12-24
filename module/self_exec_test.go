package module_test

import (
	"time"

	"github.com/cosmos/cosmos-sdk/store/v2/prefix"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/verana-labs/cosmos-group"
	"github.com/verana-labs/cosmos-group/errors"
	"github.com/verana-labs/cosmos-group/keeper"
	"github.com/verana-labs/cosmos-group/module"
)

func (s *IntegrationTestSuite) TestExecProposalExecutingItself() {
	member := s.addrs[0].String()

	// setup returns the policy and the id of its next proposal.
	setup := func(ctx sdk.Context) (string, uint64) {
		msg := &group.MsgCreateGroupWithPolicy{Admin: member, Members: []group.MemberRequest{{Address: member, Weight: "1"}}}
		s.Require().NoError(msg.SetDecisionPolicy(group.NewThresholdDecisionPolicy("1", time.Second, 0)))
		res, err := s.groupKeeper.CreateGroupWithPolicy(ctx, msg)
		s.Require().NoError(err)
		first, err := s.groupKeeper.SubmitProposal(ctx, &group.MsgSubmitProposal{GroupPolicyAddress: res.GroupPolicyAddress, Proposers: []string{member}})
		s.Require().NoError(err)
		return res.GroupPolicyAddress, first.ProposalId + 1
	}
	// submit adds a proposal that executes the proposal target, voted yes.
	submit := func(ctx sdk.Context, policy string, target uint64) uint64 {
		req := &group.MsgSubmitProposal{GroupPolicyAddress: policy, Proposers: []string{member}}
		s.Require().NoError(req.SetMsgs([]sdk.Msg{&group.MsgExec{ProposalId: target, Executor: policy}}))
		res, err := s.groupKeeper.SubmitProposal(ctx, req)
		s.Require().NoError(err)
		_, err = s.groupKeeper.Vote(ctx, &group.MsgVote{ProposalId: res.ProposalId, Voter: member, Option: group.VOTE_OPTION_YES})
		s.Require().NoError(err)
		return res.ProposalId
	}
	exec := func(ctx sdk.Context, id uint64) (*group.MsgExecResponse, error) {
		return s.groupKeeper.Exec(ctx.WithGasMeter(storetypes.NewGasMeter(2_000_000)), &group.MsgExec{ProposalId: id, Executor: member})
	}
	result := func(ctx sdk.Context, id uint64) group.ProposalExecutorResult {
		res, err := s.groupKeeper.Proposal(ctx, &group.QueryProposalRequest{ProposalId: id})
		s.Require().NoError(err)
		s.Require().Equal(group.PROPOSAL_STATUS_ACCEPTED, res.Proposal.Status)
		return res.Proposal.ExecutorResult
	}
	// noMarks requires that no proposal is left marked as being executed.
	noMarks := func(ctx sdk.Context) {
		it := prefix.NewStore(ctx.KVStore(s.key), []byte{keeper.ExecutingPrefix}).Iterator(nil, nil)
		defer it.Close()
		s.Require().False(it.Valid())
	}

	for name, tallied := range map[string]bool{"accepted at voting period end": true, "still in voting": false} {
		s.Run(name, func() {
			ctx, _ := s.ctx.CacheContext()
			policy, next := setup(ctx)
			id := submit(ctx, policy, next)
			s.Require().Equal(next, id)
			if tallied {
				ctx = ctx.WithBlockTime(ctx.BlockTime().Add(2 * time.Second))
				s.Require().NoError(module.EndBlocker(ctx, s.groupKeeper))
			}

			res, err := exec(ctx, id)
			s.Require().NoError(err)
			s.Require().Equal(group.PROPOSAL_EXECUTOR_RESULT_FAILURE, res.Result)
			s.Require().Equal(group.PROPOSAL_EXECUTOR_RESULT_FAILURE, result(ctx, id))

			noMarks(ctx)

			_, err = exec(ctx, id)
			s.Require().ErrorIs(err, errors.ErrExecRefused)
		})
	}

	s.Run("two proposals executing each other", func() {
		ctx, _ := s.ctx.CacheContext()
		policy, next := setup(ctx)
		first := submit(ctx, policy, next+1)
		second := submit(ctx, policy, next)
		s.Require().Equal([]uint64{next, next + 1}, []uint64{first, second})
		ctx = ctx.WithBlockTime(ctx.BlockTime().Add(2 * time.Second))
		s.Require().NoError(module.EndBlocker(ctx, s.groupKeeper))

		// the second fails on the first, which is being executed
		res, err := exec(ctx, first)
		s.Require().NoError(err)
		s.Require().Equal(group.PROPOSAL_EXECUTOR_RESULT_SUCCESS, res.Result)
		s.Require().Equal(group.PROPOSAL_EXECUTOR_RESULT_FAILURE, result(ctx, second))
		noMarks(ctx)
	})
}
