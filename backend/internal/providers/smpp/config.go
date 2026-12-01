package smpp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"

	"tekmapayamak/internal/providers"
)

// Bind types (core.yaml ProviderConfigSMPP.bindType).
const (
	BindTRX  = "trx"   // transceiver binds: submit and receive on one connection
	BindTxRx = "tx_rx" // a transmitter and a receiver bind per slot
)

// Concatenation modes (core.yaml ProviderConfigSMPP.concatMode).
const (
	ConcatUDH8    = "udh8"    // 8-bit reference concatenation UDH (IEI 0x00)
	ConcatUDH16   = "udh16"   // 16-bit reference concatenation UDH (IEI 0x08)
	ConcatSAR     = "sar"     // sar_msg_ref_num / sar_total_segments / sar_segment_seqnum TLVs
	ConcatPayload = "payload" // the whole text in one submit_sm's message_payload TLV
)

// Config is the account config of an SMPP account: exactly the core.yaml
// ProviderConfigSMPP keys (json tags) besides "kind". Absent keys take the
// core.yaml defaults (DefaultConfig); ParseConfig rejects unknown keys and
// out-of-range values.
type Config struct {
	Host               string `json:"host"`
	Port               int    `json:"port"`
	SystemID           string `json:"systemId"`
	SystemType         string `json:"systemType"`
	BindType           string `json:"bindType"`
	Binds              int    `json:"binds"`
	TPS                int    `json:"tps"`
	WindowSize         int    `json:"windowSize"`
	EnquireLinkSeconds int    `json:"enquireLinkSeconds"`
	SourceTON          int    `json:"sourceTon"`
	SourceNPI          int    `json:"sourceNpi"`
	DestTON            int    `json:"destTon"`
	DestNPI            int    `json:"destNpi"`
	ConcatMode         string `json:"concatMode"`
	EgressNote         string `json:"egressNote"`
}

// DefaultConfig returns the core.yaml defaults of every optional key.
// Host and SystemID are required and have no default.
func DefaultConfig() Config {
	return Config{
		Port:               2775,
		BindType:           BindTRX,
		Binds:              1,
		TPS:                50,
		WindowSize:         10,
		EnquireLinkSeconds: 30,
		SourceTON:          0,
		SourceNPI:          0,
		DestTON:            1,
		DestNPI:            1,
		ConcatMode:         ConcatUDH8,
	}
}

// ParseConfig decodes an Account.Config of kind smpp (providers.DecodeConfig
// rules: "kind" accepted, unknown keys rejected, absent keys defaulted) and
// checks every value against the core.yaml ranges. Its error messages are
// safe to show to an admin (they never contain the secret, which is not
// part of the config).
func ParseConfig(raw json.RawMessage) (Config, error) {
	c := DefaultConfig()
	if err := providers.DecodeConfig(raw, providers.KindSMPP, &c); err != nil {
		return Config{}, fmt.Errorf("smpp: config: %w", err)
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("smpp: config: %w", err)
	}
	return c, nil
}

// CheckConfig is the kind's providers.ConfigCheck (registered with
// providers.WithConfigCheck): ParseConfig without building anything.
func CheckConfig(raw json.RawMessage) error {
	_, err := ParseConfig(raw)
	return err
}

func (c Config) validate() error {
	var errs []error
	bad := func(field, why string) { errs = append(errs, fmt.Errorf("%s: %s", field, why)) }
	inRange := func(field string, v, lo, hi int) {
		if v < lo || v > hi {
			bad(field, fmt.Sprintf("must be %d..%d, got %d", lo, hi, v))
		}
	}
	switch {
	case c.Host == "":
		bad("host", "required")
	case len(c.Host) > 253:
		bad("host", "longer than 253 characters")
	}
	inRange("port", c.Port, 1, 65535)
	switch {
	case c.SystemID == "":
		bad("systemId", "required")
	case len(c.SystemID) > 15:
		bad("systemId", "longer than 15 characters")
	}
	if len(c.SystemType) > 12 {
		bad("systemType", "longer than 12 characters")
	}
	if c.BindType != BindTRX && c.BindType != BindTxRx {
		bad("bindType", "must be trx or tx_rx")
	}
	inRange("binds", c.Binds, 1, 16)
	inRange("tps", c.TPS, 1, 10000)
	inRange("windowSize", c.WindowSize, 1, 1000)
	inRange("enquireLinkSeconds", c.EnquireLinkSeconds, 5, 300)
	inRange("sourceTon", c.SourceTON, 0, 6)
	inRange("sourceNpi", c.SourceNPI, 0, 18)
	inRange("destTon", c.DestTON, 0, 6)
	inRange("destNpi", c.DestNPI, 0, 18)
	switch c.ConcatMode {
	case ConcatUDH8, ConcatUDH16, ConcatSAR, ConcatPayload:
	default:
		bad("concatMode", "must be udh8, udh16, sar or payload")
	}
	if len(c.EgressNote) > 500 {
		bad("egressNote", "longer than 500 characters")
	}
	return errors.Join(errs...)
}

// Addr is host:port for net.Dial.
func (c Config) Addr() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }
