//go:build windows && amd64

package main

// Generated from the pinned official AMD ADLX SDK.
// SDK revision: 32b5a740d42295c5dfe9026b9f52683da0f3af91

const (
	adlxSystem_GetGPUs                                       = 1
	adlxSystem_GetPerformanceMonitoringServices              = 9
	adlxGPUList_Release                                      = 1
	adlxGPUList_Size                                         = 3
	adlxGPUList_Begin                                        = 5
	adlxGPUList_End                                          = 6
	adlxGPUList_At_GPUList                                   = 11
	adlxGPU_Release                                          = 1
	adlxGPU_QueryInterface                                   = 2
	adlxGPU_Name                                             = 7
	adlxGPU_VendorId                                         = 3
	adlxGPU_DeviceId                                         = 14
	adlxGPU_TotalVRAM                                        = 11
	adlxGPU_UniqueId                                         = 18
	adlxGPU_PNPString                                        = 9
	adlxPerformanceMonitoringServices_Release                = 1
	adlxPerformanceMonitoringServices_GetCurrentGPUMetrics   = 18
	adlxPerformanceMonitoringServices_GetSupportedGPUMetrics = 21
	adlxGPUMetrics_Release                                   = 1
	adlxGPUMetrics_QueryInterface                            = 2
	adlxGPUMetrics_GPUUsage                                  = 4
	adlxGPUMetrics_GPUClockSpeed                             = 5
	adlxGPUMetrics_GPUVRAMClockSpeed                         = 6
	adlxGPUMetrics_GPUTemperature                            = 7
	adlxGPUMetrics_GPUHotspotTemperature                     = 8
	adlxGPUMetrics_GPUPower                                  = 9
	adlxGPUMetrics_GPUTotalBoardPower                        = 10
	adlxGPUMetrics_GPUFanSpeed                               = 11
	adlxGPUMetrics_GPUVRAM                                   = 12
	adlxGPUMetrics_GPUVoltage                                = 13
	adlxGPUMetricsSupport_Release                            = 1
	adlxGPUMetricsSupport_QueryInterface                     = 2
	adlxGPUMetricsSupport_IsSupportedGPUUsage                = 3
	adlxGPUMetricsSupport_IsSupportedGPUClockSpeed           = 4
	adlxGPUMetricsSupport_IsSupportedGPUVRAMClockSpeed       = 5
	adlxGPUMetricsSupport_IsSupportedGPUTemperature          = 6
	adlxGPUMetricsSupport_IsSupportedGPUHotspotTemperature   = 7
	adlxGPUMetricsSupport_IsSupportedGPUPower                = 8
	adlxGPUMetricsSupport_IsSupportedGPUTotalBoardPower      = 9
	adlxGPUMetricsSupport_IsSupportedGPUFanSpeed             = 10
	adlxGPUMetricsSupport_IsSupportedGPUVRAM                 = 11
	adlxGPUMetricsSupport_IsSupportedGPUVoltage              = 12
)
