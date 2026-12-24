package keeper

import (
	"bytes"
	"fmt"
	"time"

	"cosmossdk.io/core/address"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/log/v2"
	"github.com/cosmos/cosmos-sdk/store/v2/prefix"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/verana-labs/cosmos-group"
	"github.com/verana-labs/cosmos-group/errors"
	"github.com/verana-labs/cosmos-group/internal/orm"
)

const (
	// Group Table
	GroupTablePrefix        byte = 0x0
	GroupTableSeqPrefix     byte = 0x1
	GroupByAdminIndexPrefix byte = 0x2

	// Group Member Table
	GroupMemberTablePrefix         byte = 0x10
	GroupMemberByGroupIndexPrefix  byte = 0x11
	GroupMemberByMemberIndexPrefix byte = 0x12

	// Group Policy Table
	GroupPolicyTablePrefix        byte = 0x20
	GroupPolicyTableSeqPrefix     byte = 0x21
	GroupPolicyByGroupIndexPrefix byte = 0x22
	GroupPolicyByAdminIndexPrefix byte = 0x23

	// Proposal Table
	ProposalTablePrefix              byte = 0x30
	ProposalTableSeqPrefix           byte = 0x31
	ProposalByGroupPolicyIndexPrefix byte = 0x32
	ProposalsByVotingPeriodEndPrefix byte = 0x33
	// TallyCursorKey holds the last ProposalsByVotingPeriodEnd key the EndBlocker tallied.
	TallyCursorKey byte = 0x34
	// LateTallyPrefix holds, under their ProposalsByVotingPeriodEnd keys, the
	// proposals submitted with a voting period end already past.
	LateTallyPrefix byte = 0x35
	// ExecutingPrefix holds the ids of the proposals being executed. An entry
	// lives while the messages of its proposal run and is never committed.
	ExecutingPrefix byte = 0x36

	// Vote Table
	VoteTablePrefix           byte = 0x40
	VoteByProposalIndexPrefix byte = 0x41
	VoteByVoterIndexPrefix    byte = 0x42
)

// MaxProposalsPerBlock bounds the proposals the EndBlocker tallies, and
// separately prunes, in one block; the rest wait for the next blocks.
const MaxProposalsPerBlock = 1000

// noTallyCursor sorts before every ProposalsByVotingPeriodEnd key.
var noTallyCursor = []byte{0}

type Keeper struct {
	key storetypes.StoreKey

	accKeeper group.AccountKeeper

	// Group Table
	groupTable        orm.AutoUInt64Table
	groupByAdminIndex orm.Index

	// Group Member Table
	groupMemberTable         orm.PrimaryKeyTable
	groupMemberByGroupIndex  orm.Index
	groupMemberByMemberIndex orm.Index

	// Group Policy Table
	groupPolicySeq          orm.Sequence
	groupPolicyTable        orm.PrimaryKeyTable
	groupPolicyByGroupIndex orm.Index
	groupPolicyByAdminIndex orm.Index

	// Proposal Table
	proposalTable              orm.AutoUInt64Table
	proposalByGroupPolicyIndex orm.Index
	proposalsByVotingPeriodEnd orm.Index

	// Vote Table
	voteTable           orm.PrimaryKeyTable
	voteByProposalIndex orm.Index
	voteByVoterIndex    orm.Index

	router baseapp.MessageRouter

	config group.Config

	cdc codec.Codec
}

// NewKeeper creates a new group keeper.
func NewKeeper(storeKey storetypes.StoreKey, cdc codec.Codec, router baseapp.MessageRouter, accKeeper group.AccountKeeper, config group.Config) Keeper {
	k := Keeper{
		key:       storeKey,
		router:    router,
		accKeeper: accKeeper,
		cdc:       cdc,
	}

	groupTable, err := orm.NewAutoUInt64Table([2]byte{GroupTablePrefix}, GroupTableSeqPrefix, &group.GroupInfo{}, cdc)
	if err != nil {
		panic(err.Error())
	}
	k.groupByAdminIndex, err = orm.NewIndex(groupTable, GroupByAdminIndexPrefix, func(val any) ([]any, error) {
		addr, err := accKeeper.AddressCodec().StringToBytes(val.(*group.GroupInfo).Admin)
		if err != nil {
			return nil, err
		}
		return []any{addr}, nil
	}, []byte{})
	if err != nil {
		panic(err.Error())
	}
	k.groupTable = *groupTable

	// Group Member Table
	groupMemberTable, err := orm.NewPrimaryKeyTable([2]byte{GroupMemberTablePrefix}, &group.GroupMember{}, cdc)
	if err != nil {
		panic(err.Error())
	}
	k.groupMemberByGroupIndex, err = orm.NewIndex(groupMemberTable, GroupMemberByGroupIndexPrefix, func(val any) ([]any, error) {
		group := val.(*group.GroupMember).GroupId
		return []any{group}, nil
	}, group.GroupMember{}.GroupId)
	if err != nil {
		panic(err.Error())
	}
	k.groupMemberByMemberIndex, err = orm.NewIndex(groupMemberTable, GroupMemberByMemberIndexPrefix, func(val any) ([]any, error) {
		memberAddr := val.(*group.GroupMember).Member.Address
		addr, err := accKeeper.AddressCodec().StringToBytes(memberAddr)
		if err != nil {
			return nil, err
		}
		return []any{addr}, nil
	}, []byte{})
	if err != nil {
		panic(err.Error())
	}
	k.groupMemberTable = *groupMemberTable

	// Group Policy Table
	k.groupPolicySeq = orm.NewSequence(GroupPolicyTableSeqPrefix)
	groupPolicyTable, err := orm.NewPrimaryKeyTable([2]byte{GroupPolicyTablePrefix}, &group.GroupPolicyInfo{}, cdc)
	if err != nil {
		panic(err.Error())
	}
	k.groupPolicyByGroupIndex, err = orm.NewIndex(groupPolicyTable, GroupPolicyByGroupIndexPrefix, func(value any) ([]any, error) {
		return []any{value.(*group.GroupPolicyInfo).GroupId}, nil
	}, group.GroupPolicyInfo{}.GroupId)
	if err != nil {
		panic(err.Error())
	}
	k.groupPolicyByAdminIndex, err = orm.NewIndex(groupPolicyTable, GroupPolicyByAdminIndexPrefix, func(value any) ([]any, error) {
		admin := value.(*group.GroupPolicyInfo).Admin
		addr, err := accKeeper.AddressCodec().StringToBytes(admin)
		if err != nil {
			return nil, err
		}
		return []any{addr}, nil
	}, []byte{})
	if err != nil {
		panic(err.Error())
	}
	k.groupPolicyTable = *groupPolicyTable

	// Proposal Table
	proposalTable, err := orm.NewAutoUInt64Table([2]byte{ProposalTablePrefix}, ProposalTableSeqPrefix, &group.Proposal{}, cdc)
	if err != nil {
		panic(err.Error())
	}
	k.proposalByGroupPolicyIndex, err = orm.NewIndex(proposalTable, ProposalByGroupPolicyIndexPrefix, func(value any) ([]any, error) {
		account := value.(*group.Proposal).GroupPolicyAddress
		addr, err := accKeeper.AddressCodec().StringToBytes(account)
		if err != nil {
			return nil, err
		}
		return []any{addr}, nil
	}, []byte{})
	if err != nil {
		panic(err.Error())
	}
	k.proposalsByVotingPeriodEnd, err = orm.NewIndex(proposalTable, ProposalsByVotingPeriodEndPrefix, func(value any) ([]any, error) {
		votingPeriodEnd := value.(*group.Proposal).VotingPeriodEnd
		return []any{sdk.FormatTimeBytes(votingPeriodEnd)}, nil
	}, []byte{})
	if err != nil {
		panic(err.Error())
	}
	k.proposalTable = *proposalTable

	// Vote Table
	voteTable, err := orm.NewPrimaryKeyTable([2]byte{VoteTablePrefix}, &group.Vote{}, cdc)
	if err != nil {
		panic(err.Error())
	}
	k.voteByProposalIndex, err = orm.NewIndex(voteTable, VoteByProposalIndexPrefix, func(value any) ([]any, error) {
		return []any{value.(*group.Vote).ProposalId}, nil
	}, group.Vote{}.ProposalId)
	if err != nil {
		panic(err.Error())
	}
	k.voteByVoterIndex, err = orm.NewIndex(voteTable, VoteByVoterIndexPrefix, func(value any) ([]any, error) {
		addr, err := accKeeper.AddressCodec().StringToBytes(value.(*group.Vote).Voter)
		if err != nil {
			return nil, err
		}
		return []any{addr}, nil
	}, []byte{})
	if err != nil {
		panic(err.Error())
	}
	k.voteTable = *voteTable

	if config.MaxMetadataLen == 0 {
		config.MaxMetadataLen = group.DefaultConfig().MaxMetadataLen
	}
	if config.MaxExecutionPeriod == 0 {
		config.MaxExecutionPeriod = group.DefaultConfig().MaxExecutionPeriod
	}
	k.config = config

	return k
}

// Logger returns a module-specific logger.
func (k Keeper) Logger(ctx sdk.Context) log.Logger {
	return ctx.Logger().With("module", fmt.Sprintf("x/%s", group.ModuleName))
}

func (k Keeper) AddressCodec() address.Codec {
	return k.accKeeper.AddressCodec()
}

// GetGroupSequence returns the current value of the group table sequence
func (k Keeper) GetGroupSequence(ctx sdk.Context) uint64 {
	return k.groupTable.Sequence().CurVal(ctx.KVStore(k.key))
}

// GetGroupPolicySeq returns the current value of the group policy table sequence
func (k Keeper) GetGroupPolicySeq(ctx sdk.Context) uint64 {
	return k.groupPolicySeq.CurVal(ctx.KVStore(k.key))
}

// vpEndKey returns the ProposalsByVotingPeriodEnd key prefix of the voting period end t.
func vpEndKey(t time.Time) []byte {
	return orm.AddLengthPrefix(sdk.FormatTimeBytes(t))
}

// proposalIDOfVPEndKey returns the proposal id of a ProposalsByVotingPeriodEnd key.
func proposalIDOfVPEndKey(key []byte) uint64 {
	return orm.DecodeSequence(key[len(key)-orm.EncodedSeqLength:])
}

// firstKeys returns, in order, at most limit keys of store in [start, end).
func firstKeys(store storetypes.KVStore, start, end []byte, limit int) [][]byte {
	if start != nil && bytes.Compare(start, end) >= 0 {
		return nil
	}
	it := store.Iterator(start, end)
	defer it.Close()
	var keys [][]byte
	for ; it.Valid() && len(keys) < limit; it.Next() {
		keys = append(keys, bytes.Clone(it.Key()))
	}
	return keys
}

// markLateTally queues for the EndBlocker a proposal whose voting period end
// is already past, which the tally cursor may have passed.
func (k Keeper) markLateTally(ctx sdk.Context, proposal *group.Proposal) {
	key := append(vpEndKey(proposal.VotingPeriodEnd), orm.EncodeSequence(proposal.Id)...)
	prefix.NewStore(ctx.KVStore(k.key), []byte{LateTallyPrefix}).Set(key, []byte{})
}

// pruneProposal deletes a proposal from state.
func (k Keeper) pruneProposal(ctx sdk.Context, proposalID uint64) error {
	store := ctx.KVStore(k.key)

	err := k.proposalTable.Delete(store, proposalID)
	if err != nil {
		return err
	}

	k.Logger(ctx).Debug(fmt.Sprintf("Pruned proposal %d", proposalID))
	return nil
}

// abortProposals iterates through all proposals by group policy index
// and marks submitted proposals as aborted.
func (k Keeper) abortProposals(ctx sdk.Context, groupPolicyAddr sdk.AccAddress) error {
	proposals, err := k.proposalsByGroupPolicy(ctx, groupPolicyAddr)
	if err != nil {
		return err
	}

	for _, proposalInfo := range proposals {
		// Mark all proposals still in the voting phase as aborted.
		if proposalInfo.Status == group.PROPOSAL_STATUS_SUBMITTED {
			proposalInfo.Status = group.PROPOSAL_STATUS_ABORTED

			if err := k.proposalTable.Update(ctx.KVStore(k.key), proposalInfo.Id, &proposalInfo); err != nil {
				return err
			}
		}
	}
	return nil
}

// proposalsByGroupPolicy returns all proposals for a given group policy.
func (k Keeper) proposalsByGroupPolicy(ctx sdk.Context, groupPolicyAddr sdk.AccAddress) ([]group.Proposal, error) {
	proposalIt, err := k.proposalByGroupPolicyIndex.Get(ctx.KVStore(k.key), groupPolicyAddr.Bytes())
	if err != nil {
		return nil, err
	}
	defer proposalIt.Close()

	var proposals []group.Proposal
	for {
		var proposalInfo group.Proposal
		_, err = proposalIt.LoadNext(&proposalInfo)
		if errors.ErrORMIteratorDone.Is(err) {
			break
		}
		if err != nil {
			return proposals, err
		}

		proposals = append(proposals, proposalInfo)
	}
	return proposals, nil
}

// pruneVotes prunes all votes for a proposal from state.
func (k Keeper) pruneVotes(ctx sdk.Context, proposalID uint64) error {
	votes, err := k.votesByProposal(ctx, proposalID)
	if err != nil {
		return err
	}

	for _, v := range votes {
		err = k.voteTable.Delete(ctx.KVStore(k.key), &v)
		if err != nil {
			return err
		}
	}

	return nil
}

// votesByProposal returns all votes for a given proposal.
func (k Keeper) votesByProposal(ctx sdk.Context, proposalID uint64) ([]group.Vote, error) {
	it, err := k.voteByProposalIndex.Get(ctx.KVStore(k.key), proposalID)
	if err != nil {
		return nil, err
	}
	defer it.Close()

	var votes []group.Vote
	for {
		var vote group.Vote
		_, err = it.LoadNext(&vote)
		if errors.ErrORMIteratorDone.Is(err) {
			break
		}
		if err != nil {
			return votes, err
		}
		votes = append(votes, vote)
	}
	return votes, nil
}

// PruneProposals prunes, at most MaxProposalsPerBlock per call and in voting
// period end order, the proposals whose `voting_period_end +
// max_execution_period` is before the current block time and that
// TallyProposalsAtVPEnd has passed. The rest wait for the next calls.
func (k Keeper) PruneProposals(ctx sdk.Context) error {
	store := ctx.KVStore(k.key)
	end := vpEndKey(ctx.BlockTime().Add(-k.config.MaxExecutionPeriod))
	if cursor := store.Get([]byte{TallyCursorKey}); cursor != nil {
		if next := append(bytes.Clone(cursor), 0); bytes.Compare(next, end) < 0 {
			end = next
		}
	}
	if late := firstKeys(prefix.NewStore(store, []byte{LateTallyPrefix}), nil, end, 1); len(late) > 0 {
		end = late[0]
	}

	for _, key := range firstKeys(prefix.NewStore(store, []byte{ProposalsByVotingPeriodEndPrefix}), nil, end, MaxProposalsPerBlock) {
		var proposal group.Proposal
		if _, err := k.proposalTable.GetOne(store, proposalIDOfVPEndKey(key), &proposal); err != nil {
			return nil
		}
		if err := k.pruneProposal(ctx, proposal.Id); err != nil {
			return err
		}
		// Emit event for proposal finalized with its result
		if err := ctx.EventManager().EmitTypedEvent(
			&group.EventProposalPruned{
				ProposalId:  proposal.Id,
				Status:      proposal.Status,
				TallyResult: &proposal.FinalTallyResult,
			}); err != nil {
			return err
		}
	}

	return nil
}

// TallyProposalsAtVPEnd goes, in voting period end order and at most
// MaxProposalsPerBlock per call, through the proposals whose voting period has
// ended since the previous call: it tallies the submitted ones and prunes the
// withdrawn and aborted ones. The queued proposals are left to their own pass,
// at most MaxProposalsPerBlock per call too, so neither delays the other. The
// rest wait for the next calls.
func (k Keeper) TallyProposalsAtVPEnd(ctx sdk.Context) error {
	store := ctx.KVStore(k.key)
	index := prefix.NewStore(store, []byte{ProposalsByVotingPeriodEndPrefix})
	late := prefix.NewStore(store, []byte{LateTallyPrefix})
	end := vpEndKey(ctx.BlockTime())

	cursor := store.Get([]byte{TallyCursorKey})
	passed := cursor
	if passed == nil {
		passed = noTallyCursor
	}
	n := 0
scan:
	for {
		keys := firstKeys(index, append(bytes.Clone(passed), 0), end, MaxProposalsPerBlock)
		for _, key := range keys {
			// a queued key is passed without counting: it is read here once
			if !late.Has(key) {
				if n == MaxProposalsPerBlock {
					break scan
				}
				read, err := k.tallyVPEndKey(ctx, key)
				if err != nil {
					return err
				}
				if !read {
					break scan
				}
				n++
			}
			passed = key
		}
		if len(keys) < MaxProposalsPerBlock {
			break
		}
	}
	if !bytes.Equal(passed, cursor) {
		store.Set([]byte{TallyCursorKey}, passed)
	}

	// the queue, behind the cursor only
	for _, key := range firstKeys(late, nil, append(bytes.Clone(passed), 0), MaxProposalsPerBlock) {
		read, err := k.tallyVPEndKey(ctx, key)
		if err != nil {
			return err
		}
		if !read {
			break
		}
		late.Delete(key)
	}
	return nil
}

// tallyVPEndKey runs tallyAtVPEnd on the proposal of a ProposalsByVotingPeriodEnd
// key, if it still exists. It returns false when the proposal cannot be read.
func (k Keeper) tallyVPEndKey(ctx sdk.Context, key []byte) (bool, error) {
	var proposal group.Proposal
	_, err := k.proposalTable.GetOne(ctx.KVStore(k.key), proposalIDOfVPEndKey(key), &proposal)
	switch {
	case err == nil:
		return true, k.tallyAtVPEnd(ctx, proposal)
	case sdkerrors.ErrNotFound.Is(err):
		return true, nil
	default:
		return false, nil
	}
}

// tallyAtVPEnd prunes a withdrawn or aborted proposal whose voting period has
// ended, and tallies a submitted one.
func (k Keeper) tallyAtVPEnd(ctx sdk.Context, proposal group.Proposal) error {
	switch proposal.Status {
	case group.PROPOSAL_STATUS_ABORTED, group.PROPOSAL_STATUS_WITHDRAWN:
		if err := k.pruneProposal(ctx, proposal.Id); err != nil {
			return err
		}
		if err := k.pruneVotes(ctx, proposal.Id); err != nil {
			return err
		}
		// Emit event for proposal finalized with its result
		return ctx.EventManager().EmitTypedEvent(
			&group.EventProposalPruned{
				ProposalId: proposal.Id,
				Status:     proposal.Status,
			})
	case group.PROPOSAL_STATUS_SUBMITTED:
		policyInfo, err := k.getGroupPolicyInfo(ctx, proposal.GroupPolicyAddress)
		if err != nil {
			return errorsmod.Wrap(err, "group policy")
		}

		electorate, err := k.getGroupInfo(ctx, policyInfo.GroupId)
		if err != nil {
			return errorsmod.Wrap(err, "group")
		}

		if err := k.doTallyAndUpdate(ctx, &proposal, electorate, policyInfo); err != nil {
			return errorsmod.Wrap(err, "doTallyAndUpdate")
		}

		if err := k.proposalTable.Update(ctx.KVStore(k.key), proposal.Id, &proposal); err != nil {
			return errorsmod.Wrap(err, "proposal update")
		}
	}
	// Note: We do nothing if the proposal has been marked as ACCEPTED or
	// REJECTED.
	return nil
}
