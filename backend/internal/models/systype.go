package models

type ServerInfo struct {
	OS           string    `json:"os"`
	Hostname     string    `json:"hostname"`
	Architecture string    `json:"architecture"`
	CPUCores     int       `json:"cores"`
	TotalRAM     uint64    `json:"t_ram"`
	UsedRAM      uint64    `json:"u_ram"`
	GPUs         []GPUInfo `json:"gpus"`
}

type GPUInfo struct {
	Product string `json:"product"`
	Vendor  string `json:"vendor"`
	VRAM    uint64 `json:"vram"`
}
