// seed は、画面を試すための見本の店舗、商品、在庫、クーポンを入れる。
// 本物と同じAPIを、申込、審査、登録の順に呼ぶ。何度実行しても増えない。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	inventoryv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/inventory/v1"
	promotionv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/promotion/v1"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tsutsumi389/nakamise-platform/local"
)

const (
	waitLimit = 2 * time.Minute
	imageBase = "https://raw.githubusercontent.com/tsutsumi389/nakamise-platform/main/seed/images/"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal("見本を入れられませんでした: ", err)
	}
	fmt.Printf("見本の商品を入れました。%s を開いてください\n", local.Storefront)
}

func run(ctx context.Context) error {
	var admin local.Clients
	var categories map[string]string
	// 起動の直後は、つながるまで待つ。
	err := retry(ctx, func() (err error) {
		if admin, err = local.Admin(ctx); err != nil {
			return err
		}
		categories, err = ensureCategories(ctx, admin)
		return err
	})
	if err != nil {
		return err
	}
	if err := local.EnsureAccount(ctx, "hanako@example.com", "仲見世", "花子"); err != nil {
		return err
	}
	products := map[string]string{}
	for i, s := range shops {
		if err := seedShop(ctx, admin, categories, i, s, products); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	for _, f := range features {
		if err := seedFeature(ctx, admin, f, products); err != nil {
			return fmt.Errorf("特集「%s」: %w", f.title, err)
		}
	}
	return seedCoupon(ctx, admin, "", mallCoupon)
}

// seedFeature は、特集を作って公開する。products は、画像のファイル名から商品のIDを引く表。
// 前に作ったものは、公開をやめたり直したりした後でも、そのままにする。
func seedFeature(ctx context.Context, admin local.Clients, f feature, products map[string]string) error {
	content := &catalogv1.FeatureContent{Title: f.title, Lead: f.lead, Priority: f.priority}
	for _, s := range f.sections {
		section := &catalogv1.FeatureSection{Heading: s.heading, Text: s.text}
		for _, p := range s.products {
			section.Items = append(section.Items, &catalogv1.FeatureItem{ProductId: products[p.image], Comment: p.comment})
		}
		content.Sections = append(content.Sections, section)
	}
	res, err := admin.Feature.CreateFeature(ctx, connect.NewRequest(&catalogv1.CreateFeatureRequest{Content: content, IdempotencyKey: "seed-" + f.key}))
	if err != nil {
		return err
	}
	if got := res.Msg.GetFeature(); got.GetRevision() > 1 {
		return nil
	}
	_, err = admin.Feature.PublishFeature(ctx, connect.NewRequest(&catalogv1.PublishFeatureRequest{FeatureId: res.Msg.GetFeature().GetId()}))
	return err
}

// seedCoupon は、いまから1年使えるクーポンを作る。同じコードがあれば、そのままにする。
func seedCoupon(ctx context.Context, c local.Clients, shopID string, content *promotionv1.CouponContent) error {
	content = proto.CloneOf(content)
	content.StartsAt, content.EndsAt = timestamppb.Now(), timestamppb.New(time.Now().AddDate(1, 0, 0))
	content.PerMemberLimit, content.Listed = 100, true
	err := retry(ctx, func() error {
		_, err := c.Promotion.CreateCoupon(ctx, connect.NewRequest(&promotionv1.CreateCouponRequest{ShopId: shopID, Content: content}))
		return err
	})
	if connect.CodeOf(err) == connect.CodeAlreadyExists {
		return nil
	}
	return err
}

func ensureCategories(ctx context.Context, admin local.Clients) (map[string]string, error) {
	for _, s := range shops {
		_, err := admin.Catalog.CreateCategory(ctx, connect.NewRequest(&catalogv1.CreateCategoryRequest{Name: s.category}))
		if err != nil && connect.CodeOf(err) != connect.CodeAlreadyExists {
			return nil, err
		}
	}
	res, err := admin.Catalog.ListCategories(ctx, connect.NewRequest(&catalogv1.ListCategoriesRequest{}))
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for _, c := range res.Msg.GetCategories() {
		ids[c.GetName()] = c.GetId()
	}
	return ids, nil
}

func seedShop(ctx context.Context, admin local.Clients, categories map[string]string, i int, s shop, products map[string]string) error {
	email := fmt.Sprintf("shop%d@example.com", i+1)
	if err := local.EnsureAccount(ctx, email, s.owner, "店主"); err != nil {
		return err
	}
	c, err := local.Seller(ctx, email)
	if err != nil {
		return err
	}
	var id string
	var status sellerv1.ShopStatus
	var before *sellerv1.ShopDesign
	err = retry(ctx, func() error {
		res, err := c.Seller.ApplyShop(ctx, connect.NewRequest(&sellerv1.ApplyShopRequest{
			Profile: &sellerv1.ShopProfile{
				Name: s.name, Description: s.description, LegalName: s.name + "（見本）", Address: "東京都台東区見本町1-1",
				Phone: fmt.Sprintf("03-0000-000%d", i+1), Email: email,
				InvoiceRegistrationNumber: fmt.Sprintf("T%013d", i+1),
			},
			IdempotencyKey: "seed",
		}))
		if err != nil {
			return err
		}
		id, status, before = res.Msg.GetShop().GetId(), res.Msg.GetShop().GetStatus(), res.Msg.GetShop().GetDesign()
		return nil
	})
	if err != nil {
		return err
	}
	if status == sellerv1.ShopStatus_SHOP_STATUS_APPLIED {
		if _, err := admin.Seller.ApproveShop(ctx, connect.NewRequest(&sellerv1.ApproveShopRequest{ShopId: id, CommissionRateBps: 1000})); err != nil {
			return err
		}
	}

	// 承認が identity に届くと、持ち主が店舗を扱えるようになる。
	if err := retry(ctx, func() error {
		if ok, err := c.Owns(ctx, id); err != nil || !ok {
			return errors.Join(errors.New("店舗がまだ持ち主に結び付いていません"), err)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := closeOld(ctx, admin, id, s.name); err != nil {
		return err
	}
	if _, err := c.Seller.SetShippingRule(ctx, connect.NewRequest(&sellerv1.SetShippingRuleRequest{
		ShopId: id, ShippingRule: &sellerv1.ShippingRule{FlatFeeYen: s.shippingFee, FreeThresholdYen: s.freeFrom, RegionalFees: s.regional},
	})); err != nil {
		return err
	}
	if _, err := c.Seller.SetShippingSchedule(ctx, connect.NewRequest(&sellerv1.SetShippingScheduleRequest{ShopId: id, ShippingSchedule: s.schedule})); err != nil {
		return err
	}
	for _, p := range s.products {
		productID, err := seedProduct(ctx, admin, c, id, categories[s.category], s.tax, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p.name, err)
		}
		products[p.image] = productID
	}
	// 見た目を直した後に実行しても、元に戻さない。
	if proto.Size(before) == 0 {
		if _, err := c.Seller.SetShopDesign(ctx, connect.NewRequest(&sellerv1.SetShopDesignRequest{ShopId: id, Design: s.design.toProto(products)})); err != nil {
			return err
		}
	}
	if s.coupon != nil {
		return seedCoupon(ctx, c, id, s.coupon)
	}
	return nil
}

func image(name string) string {
	if name == "" {
		return ""
	}
	return imageBase + name + ".png"
}

func (d design) toProto(products map[string]string) *sellerv1.ShopDesign {
	res := &sellerv1.ShopDesign{
		LogoUrl: image(d.logo), CoverImageUrl: image(d.cover), Tagline: d.tagline, Color: d.color, Announcement: d.announcement,
		CoverLayout: d.layout, HeadingFont: d.font, ProductLayout: d.list,
	}
	for _, s := range d.sections {
		section := &sellerv1.ShopSection{Heading: s.heading, Text: s.text, ImageUrl: image(s.image)}
		for _, p := range s.products {
			section.ProductIds = append(section.ProductIds, products[p])
		}
		res.Sections = append(res.Sections, section)
	}
	return res
}

// closeOld は、ログインの仕組みができる前に入れた、同じ名前の見本の店舗を閉じる。
func closeOld(ctx context.Context, admin local.Clients, id, name string) error {
	req := &sellerv1.ListShopsRequest{PageSize: 100}
	for {
		res, err := admin.Seller.ListShops(ctx, connect.NewRequest(req))
		if err != nil {
			return err
		}
		for _, s := range res.Msg.GetShops() {
			open := s.GetStatus() == sellerv1.ShopStatus_SHOP_STATUS_ACTIVE || s.GetStatus() == sellerv1.ShopStatus_SHOP_STATUS_SUSPENDED
			if s.GetId() == id || s.GetProfile().GetLegalName() != name+"（見本）" || !open {
				continue
			}
			if _, err := admin.Seller.CloseShop(ctx, connect.NewRequest(&sellerv1.CloseShopRequest{ShopId: s.GetId()})); err != nil {
				return err
			}
		}
		if req.PageToken = res.Msg.GetNextPageToken(); req.PageToken == "" {
			return nil
		}
	}
}

func seedProduct(ctx context.Context, admin, c local.Clients, shopID, categoryID string, tax catalogv1.TaxCategory, p product) (string, error) {
	req := &catalogv1.CreateProductRequest{
		ShopId: shopID, IdempotencyKey: "seed-" + p.image,
		Content: &catalogv1.ProductContent{
			Name: p.name, Description: p.description, CategoryId: categoryID, ImageUrls: []string{image(p.image)}, TaxCategory: tax, Options: p.options,
		},
	}
	for i, k := range p.skus {
		req.Skus = append(req.Skus, &catalogv1.SkuInput{Code: fmt.Sprintf("%s-%d", p.image, i+1), Name: k.name, PriceYen: k.price})
	}
	var created *catalogv1.Product
	// 店舗の承認が catalog に届くまで、少し時間がかかる。
	err := retry(ctx, func() error {
		res, err := c.Catalog.CreateProduct(ctx, connect.NewRequest(req))
		if err != nil {
			return err
		}
		created = res.Msg.GetProduct()
		return nil
	})
	if err != nil {
		return "", err
	}
	// 選択肢ができる前に入れた見本には、後から足す。
	if len(p.options) > 0 && len(created.GetContent().GetOptions()) == 0 {
		content := created.GetContent()
		content.Options = p.options
		var skus []*catalogv1.SkuInput
		for _, k := range created.GetSkus() {
			skus = append(skus, &catalogv1.SkuInput{Id: k.GetId(), Code: k.GetCode(), Name: k.GetName(), PriceYen: k.GetPriceYen()})
		}
		if _, err := c.Catalog.UpdateProduct(ctx, connect.NewRequest(&catalogv1.UpdateProductRequest{ShopId: shopID, ProductId: created.GetId(), Content: content, Skus: skus})); err != nil {
			return "", err
		}
	}
	if created.GetStatus() == catalogv1.ProductStatus_PRODUCT_STATUS_DRAFT {
		if _, err := c.Catalog.SubmitProduct(ctx, connect.NewRequest(&catalogv1.SubmitProductRequest{ShopId: shopID, ProductId: created.GetId()})); err != nil {
			return "", err
		}
		if _, err := admin.Catalog.ApproveProduct(ctx, connect.NewRequest(&catalogv1.ApproveProductRequest{ShopId: shopID, ProductId: created.GetId()})); err != nil {
			return "", err
		}
	}
	for i, k := range p.skus {
		if k.stock == 0 {
			continue
		}
		skuID := created.GetSkus()[i].GetId()
		// SKUの登録が inventory に届くまで、少し時間がかかる。
		if err := retry(ctx, func() error {
			_, err := c.Inventory.ReceiveStock(ctx, connect.NewRequest(&inventoryv1.ReceiveStockRequest{
				ShopId: shopID, SkuId: skuID, Quantity: k.stock, Note: "見本の入荷", IdempotencyKey: "seed-" + skuID,
			}))
			return err
		}); err != nil {
			return "", err
		}
	}
	return created.GetId(), nil
}

// retry は、起動中や、イベントがまだ届いていないときの失敗だけをやり直す。
func retry(ctx context.Context, fn func() error) error {
	for {
		err := fn()
		if err == nil {
			return nil
		}
		switch connect.CodeOf(err) {
		case connect.CodeInvalidArgument, connect.CodePermissionDenied, connect.CodeAlreadyExists:
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(errors.New("時間内に終わりませんでした"), err)
		case <-time.After(300 * time.Millisecond):
		}
	}
}
