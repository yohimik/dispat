package cli

import (
	"fmt"

	"github.com/rs/zerolog"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/logbridge"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	unnamedSonicNetworkErrorFormat  = "--network %q: no named networks are configured in %s"
	sonicNetworkLogMessage          = "Sonic network"
	sonicNetworkOverrideMessage     = "--network overrides the configured sonic.network"
	unusedSonicNetworkWarningFormat = "--network %q selects a Sonic network, but this command opens no marketplace job"
)

// sonicNetworkRequest is the --network value of one invocation and whether it was passed.
type sonicNetworkRequest struct {
	name        string
	isRequested bool
}

// sonicBlockOf is the sonic block a command reads: a miner's own, or the project's marketplace.
func sonicBlockOf(cmd string) string {
	if cmd == cmdMiner {
		return config.MinerSonicBlock
	}
	return config.ProjectSonicBlock
}

// checkSonicNetwork refuses --network on a command whose sonic block is absent or flat: the flag selects a named
// entry, and a run that silently used the only network there is would be on a network nobody asked for.
func checkSonicNetwork(cfg *config.File, cmd string, request sonicNetworkRequest) error {
	if !request.isRequested {
		return nil
	}
	block := sonicBlockOf(cmd)
	if cfg != nil {
		if selection, ok := config.FindSonicNetwork(cfg, block); ok && selection.IsNamed() {
			return nil
		}
	}
	return fmt.Errorf(unnamedSonicNetworkErrorFormat, request.name, block)
}

// logSonicNetwork tells the user once which network the command uses, and warns when --network replaced the
// configured one. The RPC endpoint and the signer stay out of it: both are secrets behind environment variables.
func logSonicNetwork(log zerolog.Logger, cfg *config.File, cmd string) {
	selection, ok := config.FindSonicNetwork(cfg, sonicBlockOf(cmd))
	if !ok {
		return
	}
	if selection.IsOverridden {
		logbridge.FromZerolog(log).Warn(sonicNetworkOverrideMessage,
			logger.Str("network", selection.Name),
			logger.Str("configured", selection.ConfiguredName),
		)
	}
	logbridge.FromZerolog(log).Info(sonicNetworkLogMessage, sonicNetworkFields(selection)...)
}

func sonicNetworkFields(selection public.SonicNetworkSelection) []logger.Field {
	fields := []logger.Field{logger.Str("block", selection.Block)}
	if selection.IsNamed() {
		fields = append(fields, logger.Str("network", selection.Name))
	}
	return append(fields, logger.Uint64("chainId", selection.ChainID), logger.Str("marketplace", selection.Marketplace))
}

// logRunSonicNetwork names the network a release or a run opens marketplace jobs on. --network on one that opens
// none is accepted, since the named block answers it, but warned about: the command runs locally while the user
// asked for a network.
func logRunSonicNetwork(log zerolog.Logger, cfg *config.File, cmd string, request sonicNetworkRequest) {
	if isMarketplaceUsedBy(cfg, cmd) {
		logSonicNetwork(log, cfg, cmd)
		return
	}
	if request.isRequested {
		if bridge := logbridge.FromZerolog(log); bridge.IsEnabled(logger.LevelWarn) {
			bridge.Warn(fmt.Sprintf(unusedSonicNetworkWarningFormat, request.name))
		}
	}
}

// isMarketplaceUsedBy reports whether a release or a run can open marketplace jobs, which is when it names the
// network it would open them on.
func isMarketplaceUsedBy(cfg *config.File, cmd string) bool {
	if cmd != cmdRelease && cmd != cmdRun {
		return false
	}
	if cfg.Execution == nil || cfg.Execution.Decentralized == nil || !cfg.Execution.Decentralized.Enabled {
		return false
	}
	market := cfg.Execution.Decentralized
	if cmd == cmdRelease {
		return market.Releases
	}
	return market.Tasks
}
