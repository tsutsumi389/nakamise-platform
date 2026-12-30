package main

import (
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	promotionv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/promotion/v1"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"
)

type sku struct {
	name  string
	price int64
	stock int64
}

type product struct {
	image       string // 画像のファイル名。SKUの番号にも使う
	name        string
	description string
	skus        []sku
}

type shop struct {
	owner       string // 持ち主の姓
	name        string
	description string
	category    string
	tax         catalogv1.TaxCategory
	shippingFee int64
	freeFrom    int64
	regional    []*sellerv1.RegionalFee    // 基本の送料と違う都道府県
	schedule    *sellerv1.ShippingSchedule // 発送までの日数と休業日
	coupon      *promotionv1.CouponContent // なければ nil
	products    []product
}

// mallCoupon は、モールが負担する見本のクーポン。
var mallCoupon = &promotionv1.CouponContent{Code: "NAKAMISE300", Name: "はじめての仲見世", AmountYen: 300, MinPurchaseYen: 2000}

func fees(byPrefecture map[string]int64) (res []*sellerv1.RegionalFee) {
	for p, yen := range byPrefecture {
		res = append(res, &sellerv1.RegionalFee{Prefecture: p, FeeYen: yen})
	}
	return res
}

// 店舗も商品も架空のもの。
var shops = []shop{
	{
		owner: "丸吉", name: "うつわ まるよし", description: "毎日の食卓で使ううつわを扱う店です。", category: "食器",
		tax: catalogv1.TaxCategory_TAX_CATEGORY_STANDARD, shippingFee: 800, freeFrom: 8000,
		regional: fees(map[string]int64{"北海道": 1500, "沖縄県": 2000}),
		schedule: &sellerv1.ShippingSchedule{LeadDays: 3, ClosedWeekdays: []int32{0, 6}},
		coupon:   &promotionv1.CouponContent{Code: "UTSUWA10", Name: "うつわ10%引き", Percent: 10, MaxDiscountYen: 1000, MinPurchaseYen: 3000},
		products: []product{
			{"chawan", "波もようの茶碗", "手になじむ大きさの茶碗です。\n直径12cm、高さ6cm。電子レンジと食洗機で使えます。", []sku{{"白", 1800, 24}, {"藍", 1980, 3}}},
			{"yunomi", "細長い湯呑", "熱いお茶が冷めにくい、厚手の湯呑です。\n容量は小が180ml、大が260mlです。", []sku{{"小", 1500, 12}, {"大", 1900, 0}}},
			{"sara", "藍絵の丸皿", "縁に花びらを描いた平皿です。直径24cm。", []sku{{"1枚", 2800, 15}, {"5枚組", 12800, 2}}},
		},
	},
	{
		owner: "花川", name: "布もの 花川", description: "手ぬぐいと、布で包む道具の店です。", category: "布もの",
		tax: catalogv1.TaxCategory_TAX_CATEGORY_STANDARD, shippingFee: 300, freeFrom: 5000,
		schedule: &sellerv1.ShippingSchedule{LeadDays: 2, ClosedWeekdays: []int32{3}},
		products: []product{
			{"tenugui", "輪つなぎの手ぬぐい", "綿100%。使うほどやわらかくなります。\n約34cm×90cm。", []sku{{"赤", 1200, 40}}},
			{"kinchaku", "水玉の巾着", "小物をまとめるのにちょうどよい、裏地つきの巾着です。", []sku{{"小", 1400, 9}, {"大", 2100, 4}}},
			{"furoshiki", "青緑のふろしき", "一升瓶や弁当箱を包める、70cm角のふろしきです。", []sku{{"70cm", 2600, 0}}},
		},
	},
	{
		owner: "瓢", name: "菓子舗 ひさご", description: "焼き菓子と干菓子の店です。", category: "菓子",
		tax: catalogv1.TaxCategory_TAX_CATEGORY_REDUCED, shippingFee: 600, freeFrom: 0,
		regional: fees(map[string]int64{"北海道": 1100, "沖縄県": 1600}),
		schedule: &sellerv1.ShippingSchedule{LeadDays: 1},
		products: []product{
			{"dorayaki", "つぶあんのどら焼き", "厚めの生地で、つぶあんをはさみました。\n賞味期限は製造から5日です。\n原材料に小麦、卵を含みます。", []sku{{"5個入り", 1300, 18}, {"10個入り", 2500, 6}}},
			{"senbei", "しょうゆせんべい", "炭火で焼き、しょうゆを二度塗りしました。\n原材料に小麦、大豆を含みます。", []sku{{"8枚入り", 900, 50}}},
			{"konpeito", "四色の金平糖", "口の中でゆっくり溶ける、小さな砂糖菓子です。", []sku{{"60g", 600, 5}}},
		},
	},
}
