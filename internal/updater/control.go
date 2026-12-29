package updater

// 阶段序号固定，断网重放无需猜测上一份报告是否到达。相同终态共享序号。
func StateVersion(status string) int {
	switch status {
	case "pending":
		return 0
	case "claimed":
		return 1
	case "downloading":
		return 2
	case "switching":
		return 3
	case "verifying":
		return 4
	case "confirmed":
		return 5
	case "rolling_back":
		return 6
	case "succeeded", "rolled_back", "failed", "expired":
		return 7
	}
	return -1
}

func CanAdvance(from, to string) bool {
	if StateVersion(from) < 0 || StateVersion(from) >= 7 {
		return false
	}
	switch to {
	case "claimed":
		return from == "pending"
	case "downloading":
		return from == "claimed"
	case "switching":
		return from == "downloading" || from == "claimed"
	case "verifying":
		return from == "switching"
	case "confirmed":
		return from == "verifying"
	case "succeeded":
		return from == "confirmed"
	case "rolling_back":
		return from == "switching" || from == "verifying" || from == "confirmed"
	case "rolled_back":
		return from != "pending"
	case "failed":
		return from != "pending" && from != "rolling_back"
	case "expired":
		return StateVersion(from) < 3
	}
	return false
}
