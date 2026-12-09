package module_test

import (
	"encoding/binary"
	"time"

	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/auth/vesting"
	vestingtypes "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"
	"github.com/verana-labs/cosmos-group"
	"github.com/verana-labs/cosmos-group/keeper"
)

func (s *IntegrationTestSuite) TestCreateGroupPolicyOnOccupiedAddress() {
	vestingtypes.RegisterInterfaces(s.interfaceRegistry)
	bondDenom, err := s.stakingKeeper.BondDenom(s.ctx)
	s.Require().NoError(err)
	coins := sdk.NewCoins(sdk.NewInt64Coin(bondDenom, 7))
	from := s.addrs[0]

	specs := map[string]struct {
		occupy    func(addr sdk.AccAddress)
		claimed   bool
		spendable sdk.Coins
	}{
		"funded by a send": {
			occupy: func(addr sdk.AccAddress) {
				s.Require().NoError(s.bankKeeper.SendCoins(s.ctx, from, addr, coins))
			},
			claimed:   true,
			spendable: coins,
		},
		"permanent locked account": {
			occupy: func(addr sdk.AccAddress) {
				_, err := vesting.NewMsgServerImpl(s.accountKeeper, s.bankKeeper).CreatePermanentLockedAccount(s.ctx, &vestingtypes.MsgCreatePermanentLockedAccount{
					FromAddress: from.String(),
					ToAddress:   addr.String(),
					Amount:      coins,
				})
				s.Require().NoError(err)
			},
			claimed:   true,
			spendable: sdk.NewCoins(),
		},
		"account with a public key": {
			occupy: func(addr sdk.AccAddress) {
				acc := s.accountKeeper.NewAccountWithAddress(s.ctx, addr)
				s.Require().NoError(acc.SetPubKey(secp256k1.GenPrivKey().PubKey()))
				s.accountKeeper.SetAccount(s.ctx, acc)
			},
		},
		"module account": {
			occupy: func(addr sdk.AccAddress) {
				acc := authtypes.NewModuleAccount(authtypes.NewBaseAccountWithAddress(addr), "occupier")
				s.accountKeeper.SetAccount(s.ctx, s.accountKeeper.NewAccount(s.ctx, acc))
			},
		},
	}
	for name, spec := range specs {
		s.Run(name, func() {
			seq := s.groupKeeper.GetGroupPolicySeq(s.ctx) + 1
			derivationKey := make([]byte, 8)
			binary.BigEndian.PutUint64(derivationKey, seq)
			cred, err := authtypes.NewModuleCredential(group.ModuleName, []byte{keeper.GroupPolicyTablePrefix}, derivationKey)
			s.Require().NoError(err)
			addr := sdk.AccAddress(cred.Address())
			spec.occupy(addr)
			before := s.accountKeeper.GetAccount(s.ctx, addr)

			msg := &group.MsgCreateGroupWithPolicy{
				Admin:   from.String(),
				Members: []group.MemberRequest{{Address: s.addrs[1].String(), Weight: "1"}},
			}
			s.Require().NoError(msg.SetDecisionPolicy(group.NewThresholdDecisionPolicy("1", time.Second, 0)))
			res, err := s.groupKeeper.CreateGroupWithPolicy(s.ctx, msg)
			s.Require().NoError(err)

			if !spec.claimed {
				s.Require().NotEqual(addr.String(), res.GroupPolicyAddress)
				s.Require().Equal(before, s.accountKeeper.GetAccount(s.ctx, addr))
				return
			}
			s.Require().Equal(addr.String(), res.GroupPolicyAddress)
			s.Require().Equal(seq, s.groupKeeper.GetGroupPolicySeq(s.ctx))
			acc := s.accountKeeper.GetAccount(s.ctx, addr)
			s.Require().IsType(before, acc)
			s.Require().True(cred.Equals(acc.GetPubKey()))
			s.Require().Equal(before.GetAccountNumber(), acc.GetAccountNumber())
			s.Require().Equal(coins, s.bankKeeper.GetAllBalances(s.ctx, addr))
			s.Require().Equal(spec.spendable, s.bankKeeper.SpendableCoins(s.ctx, addr))
		})
	}
}
