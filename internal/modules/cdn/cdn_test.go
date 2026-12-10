package cdn

import "testing"

// TestNeedsRebound 换绑判定边界：用户在 CDN 管理里改选套餐/购买记录时
// 对已有绑定触发 update 换绑（2026-12-10 用户 #28 建成后想换 #43 的场景）。
func TestNeedsRebound(t *testing.T) {
	cases := []struct {
		name              string
		exist             CdnSite
		packageID         int64
		soldPackageID     int64
		want              bool
	}{
		{"未选套餐保持原绑定", CdnSite{PackageID: 5, SoldPackageID: 28}, 0, 0, false},
		{"同产品同记录不换", CdnSite{PackageID: 5, SoldPackageID: 43}, 5, 43, false},
		{"同产品换记录（28→43）", CdnSite{PackageID: 5, SoldPackageID: 28}, 5, 43, true},
		{"不同产品换绑", CdnSite{PackageID: 5, SoldPackageID: 43}, 3, 24, true},
		{"历史绑定仅记产品+新选记录", CdnSite{PackageID: 5, SoldPackageID: 0}, 5, 43, true},
		{"历史绑定仅记产品+未选记录", CdnSite{PackageID: 5, SoldPackageID: 0}, 5, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := needsRebound(tc.exist, tc.packageID, tc.soldPackageID); got != tc.want {
				t.Fatalf("needsRebound(%+v, %d, %d) = %v, want %v", tc.exist, tc.packageID, tc.soldPackageID, got, tc.want)
			}
		})
	}
}