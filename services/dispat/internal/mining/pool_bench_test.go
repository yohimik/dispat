//go:build !tinygo && !windows

package mining

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	benchmarkPoolRewardWei     = 2
	benchmarkPoolBondTenthsWei = 11
	benchmarkPoolAgeSeconds    = 4 * 86400
	benchmarkReadMethod        = "eth_call"
)

// BenchmarkPoolCheck measures one pool check of a new bonded job against the loopback chain when the pool map holds
// every wallet that ever bonded, some of which have left (bond zero). It reports the chain reads per check, the
// figure a zero-bond skip would cut.
func BenchmarkPoolCheck(b *testing.B) {
	for _, shape := range []struct {
		wallets, left int
	}{{100, 0}, {100, 90}, {10_000, 0}, {10_000, 9_000}} {
		b.Run(fmt.Sprintf("wallets-%d-left-%d", shape.wallets, shape.left), func(b *testing.B) {
			f := newBondedFake(b)
			bond := new(big.Int).Div(sonictest.Wei(benchmarkPoolBondTenthsWei), big.NewInt(10))
			for i := range shape.wallets {
				f.node.Bond(benchmarkJuror(i), bond)
			}
			f.node.Rewind(benchmarkPoolAgeSeconds)
			for i := range shape.left {
				f.node.Bond(benchmarkJuror(i), new(big.Int).Neg(bond))
			}
			desk, _ := f.projectDesk("CLIENT", "50 S")
			gross := sonictest.Wei(benchmarkPoolRewardWei)
			_, err := desk.market.pool(b.Context(), gross, 0)
			require.NoError(b, err, "the first check reads the bond events into the journal")
			reads := f.faults.Calls(benchmarkReadMethod)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				report, err := desk.market.pool(b.Context(), gross, 0)
				require.NoError(b, err)
				require.Equal(b, shape.wallets-shape.left, report.Wallets)
			}
			b.ReportMetric(float64(f.faults.Calls(benchmarkReadMethod)-reads)/float64(b.N), "reads/op")
		})
	}
}

func benchmarkJuror(index int) common.Address {
	return common.BigToAddress(big.NewInt(int64(0x10000 + index)))
}

// TestAJurorThatLeftIsReadOnlyForJobsCreatedWhileItBonded pins the zero-bond skip: a new job's pool check reads no
// bond of a wallet that left, and a job created while that wallet still bonded counts its bond as before.
func TestAJurorThatLeftIsReadOnlyForJobsCreatedWhileItBonded(t *testing.T) {
	f := newBondedFake(t)
	bond := new(big.Int).Div(sonictest.Wei(benchmarkPoolBondTenthsWei), big.NewInt(10))
	for i := range 80 {
		f.node.Bond(benchmarkJuror(i), bond)
	}
	f.node.Rewind(benchmarkPoolAgeSeconds)
	f.node.Mine(1)
	created := f.node.Head()
	for i := range 10 {
		f.node.Bond(benchmarkJuror(i), new(big.Int).Neg(bond))
	}
	desk, _ := f.projectDesk("CLIENT", "50 S")
	gross := sonictest.Wei(benchmarkPoolRewardWei)
	_, err := desk.market.pool(t.Context(), gross, 0)
	require.NoError(t, err)
	reads := f.faults.Calls(benchmarkReadMethod)
	report, err := desk.market.pool(t.Context(), gross, 0)
	require.NoError(t, err)
	require.Equal(t, 70, report.Wallets, "the ten that left hold no ticket of a new job")
	perCheck := f.faults.Calls(benchmarkReadMethod) - reads
	require.Less(t, perCheck, 2*80, "two bond reads per wallet still bonded, none for the ten that left")
	reads = f.faults.Calls(benchmarkReadMethod)
	report, err = desk.market.pool(t.Context(), gross, created)
	require.NoError(t, err)
	require.Equal(t, 80, report.Wallets, "a job created before they left still seats their bond")
	require.Greater(t, f.faults.Calls(benchmarkReadMethod)-reads-perCheck, 10*2, "the created job reads the ten departed wallets too")
}
