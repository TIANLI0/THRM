package coreapp

import (
	"slices"

	"github.com/TIANLI0/THRM/internal/types"
)

func cloneIntSlice(input []int) []int {
	if len(input) == 0 {
		return nil
	}
	out := make([]int, len(input))
	copy(out, input)
	return out
}

// preserveLearnedState 用核心当前的学习结果覆盖 dst 中对应字段（dst 通常来自 GUI）。
func preserveLearnedState(dst *types.SmartControlConfig, current types.SmartControlConfig) {
	dst.LearnedOffsets = cloneIntSlice(current.LearnedOffsets)
	dst.LearnedOffsetsHeat = cloneIntSlice(current.LearnedOffsetsHeat)
	dst.LearnedOffsetsCool = cloneIntSlice(current.LearnedOffsetsCool)
	dst.LearnedRateHeat = cloneIntSlice(current.LearnedRateHeat)
	dst.LearnedRateCool = cloneIntSlice(current.LearnedRateCool)
	dst.LearnedOffsetsByProfile = nil
	if current.LearnedOffsetsByProfile != nil {
		dst.LearnedOffsetsByProfile = make(map[string][]int, len(current.LearnedOffsetsByProfile))
		for id, offsets := range current.LearnedOffsetsByProfile {
			dst.LearnedOffsetsByProfile[id] = cloneIntSlice(offsets)
		}
	}
}

func syncSmartControlOffsetsForActiveProfile(cfg *types.AppConfig) bool {
	if cfg == nil {
		return false
	}
	if cfg.SmartControl.LearnedOffsetsByProfile == nil {
		cfg.SmartControl.LearnedOffsetsByProfile = map[string][]int{}
	}
	activeID := cfg.ActiveFanCurveProfileID
	if activeID == "" {
		return false
	}

	changed := false
	if _, ok := cfg.SmartControl.LearnedOffsetsByProfile[activeID]; !ok {
		// 仅首次迁移没有分方案数据的旧配置。新建、导入或首次切换到
		// 另一条曲线时，当前全局副本属于上一个方案。
		if len(cfg.SmartControl.LearnedOffsetsByProfile) == 0 && cfg.SmartControl.LearnedOffsets != nil {
			cfg.SmartControl.LearnedOffsetsByProfile[activeID] = cloneIntSlice(cfg.SmartControl.LearnedOffsets)
			changed = true
		} else {
			cfg.SmartControl.LearnedOffsetsByProfile[activeID] = make([]int, len(cfg.FanCurve))
			changed = true
		}
	}

	loaded := cfg.SmartControl.LearnedOffsetsByProfile[activeID]
	if loaded == nil {
		loaded = make([]int, len(cfg.FanCurve))
		cfg.SmartControl.LearnedOffsetsByProfile[activeID] = loaded
		changed = true
	}
	if cfg.SmartControl.LearnedOffsets == nil || len(cfg.SmartControl.LearnedOffsets) != len(loaded) {
		cfg.SmartControl.LearnedOffsets = cloneIntSlice(loaded)
		changed = true
	} else {
		for i := range loaded {
			if cfg.SmartControl.LearnedOffsets[i] != loaded[i] {
				cfg.SmartControl.LearnedOffsets = cloneIntSlice(loaded)
				changed = true
				break
			}
		}
	}
	return changed
}

// 修改曲线后只保留温度、转速都未改动的点。插入或删除曲线点时不能
// 按旧下标搬运偏移，用户刚修改过的点也应从设定值重新开始。
func remapCurveOffsets(cfg *types.AppConfig, id string, before, after []types.FanCurvePoint) {
	if slices.Equal(before, after) {
		return
	}
	offsets := cfg.SmartControl.LearnedOffsetsByProfile[id]
	if len(offsets) == 0 {
		return
	}
	byPoint := make(map[types.FanCurvePoint]int, len(before))
	for i, point := range before {
		if i < len(offsets) {
			byPoint[point] = offsets[i]
		}
	}
	next := make([]int, len(after))
	for i, point := range after {
		next[i] = byPoint[point]
	}
	cfg.SmartControl.LearnedOffsetsByProfile[id] = next
}

func storeSmartControlOffsetsForActiveProfile(cfg *types.AppConfig) bool {
	if cfg == nil {
		return false
	}
	activeID := cfg.ActiveFanCurveProfileID
	if activeID == "" {
		return false
	}
	if cfg.SmartControl.LearnedOffsetsByProfile == nil {
		cfg.SmartControl.LearnedOffsetsByProfile = map[string][]int{}
	}
	cfg.SmartControl.LearnedOffsetsByProfile[activeID] = cloneIntSlice(cfg.SmartControl.LearnedOffsets)
	storeSmartControlPrefsForActiveProfile(cfg)
	return true
}

// storeSmartControlPrefsForActiveProfile 把当前学习偏好（目标温度/学习倾向）
// 记到当前曲线方案名下。噪音校准是全局的，不在此列。
func storeSmartControlPrefsForActiveProfile(cfg *types.AppConfig) {
	activeID := cfg.ActiveFanCurveProfileID
	if activeID == "" {
		return
	}
	if cfg.SmartControl.TargetTempByProfile == nil {
		cfg.SmartControl.TargetTempByProfile = map[string]int{}
	}
	if cfg.SmartControl.LearningBiasByProfile == nil {
		cfg.SmartControl.LearningBiasByProfile = map[string]string{}
	}
	cfg.SmartControl.TargetTempByProfile[activeID] = cfg.SmartControl.TargetTemp
	cfg.SmartControl.LearningBiasByProfile[activeID] = types.NormalizeLearningBias(cfg.SmartControl.LearningBias)
}

// loadSmartControlPrefsForActiveProfile 切换曲线方案后，恢复该方案记忆的
// 目标温度与学习倾向；没有记忆时保持当前值（随后由 store 落表）。
func loadSmartControlPrefsForActiveProfile(cfg *types.AppConfig) {
	activeID := cfg.ActiveFanCurveProfileID
	if activeID == "" {
		return
	}
	if temp, ok := cfg.SmartControl.TargetTempByProfile[activeID]; ok && temp >= 45 && temp <= 90 {
		cfg.SmartControl.TargetTemp = temp
	}
	if bias, ok := cfg.SmartControl.LearningBiasByProfile[activeID]; ok {
		cfg.SmartControl.LearningBias = types.NormalizeLearningBias(bias)
	}
}
