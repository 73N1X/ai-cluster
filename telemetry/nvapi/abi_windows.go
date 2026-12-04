//go:build windows && amd64

package nvapi

const (
	idInitialize  uint32 = 0x0150e828
	idUnload      uint32 = 0xd22bdd7e
	idEnumerate   uint32 = 0xe5ac921f
	idLogical     uint32 = 0xadd604d1
	idLogicalInfo uint32 = 0x842b066e
	idUtilization uint32 = 0x60ded2ed
	idClocks      uint32 = 0xdcb616c3
	idThermal     uint32 = 0xe3640a56
	idTach        uint32 = 0x5f608315
	idPstate      uint32 = 0x927da4f6
	idWidth       uint32 = 0xd048c3b1
	idAdapterID   uint32 = 0x0ff07fde
)
