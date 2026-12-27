// seed は、画面を試すための見本の店舗、商品、在庫を入れる。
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
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"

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
	for i, s := range shops {
		if err := seedShop(ctx, admin, categories, i, s); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return nil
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

func seedShop(ctx context.Context, admin local.Clients, categories map[string]string, i int, s shop) error {
	owner := fmt.Sprintf("seed-owner-%d", i+1)
	applicant, err := local.Seller(ctx, owner)
	if err != nil {
		return err
	}
	var id string
	var status sellerv1.ShopStatus
	err = retry(ctx, func() error {
		res, err := applicant.Seller.ApplyShop(ctx, connect.NewRequest(&sellerv1.ApplyShopRequest{
			Profile: &sellerv1.ShopProfile{
				Name: s.name, Description: s.description, LegalName: s.name + "（見本）", Address: "東京都台東区見本町1-1",
				Phone: fmt.Sprintf("03-0000-000%d", i+1), Email: fmt.Sprintf("shop%d@example.com", i+1),
			},
			IdempotencyKey: "seed",
		}))
		if err != nil {
			return err
		}
		id, status = res.Msg.GetShop().GetId(), res.Msg.GetShop().GetStatus()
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

	c, err := local.Seller(ctx, owner, id)
	if err != nil {
		return err
	}
	if _, err := c.Seller.SetShippingRule(ctx, connect.NewRequest(&sellerv1.SetShippingRuleRequest{
		ShopId: id, ShippingRule: &sellerv1.ShippingRule{FlatFeeYen: s.shippingFee, FreeThresholdYen: s.freeFrom},
	})); err != nil {
		return err
	}
	for _, p := range s.products {
		if err := seedProduct(ctx, admin, c, id, categories[s.category], s.tax, p); err != nil {
			return fmt.Errorf("%s: %w", p.name, err)
		}
	}
	return nil
}

func seedProduct(ctx context.Context, admin, c local.Clients, shopID, categoryID string, tax catalogv1.TaxCategory, p product) error {
	req := &catalogv1.CreateProductRequest{
		ShopId: shopID, IdempotencyKey: "seed-" + p.image,
		Content: &catalogv1.ProductContent{
			Name: p.name, Description: p.description, CategoryId: categoryID, ImageUrls: []string{imageBase + p.image + ".png"}, TaxCategory: tax,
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
		return err
	}
	if created.GetStatus() == catalogv1.ProductStatus_PRODUCT_STATUS_DRAFT {
		if _, err := c.Catalog.SubmitProduct(ctx, connect.NewRequest(&catalogv1.SubmitProductRequest{ShopId: shopID, ProductId: created.GetId()})); err != nil {
			return err
		}
		if _, err := admin.Catalog.ApproveProduct(ctx, connect.NewRequest(&catalogv1.ApproveProductRequest{ShopId: shopID, ProductId: created.GetId()})); err != nil {
			return err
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
			return err
		}
	}
	return nil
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
