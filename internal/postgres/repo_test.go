package postgres

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/ilyutsik/pre-trainee-practice/internal/store"
)

var repo *Repo
var db *sql.DB

func TestMain(m *testing.M) {
	code := m.Run()
	if db != nil {
		db.Close()
	}
	os.Exit(code)
}

func setup(t *testing.T) context.Context {
	t.Helper()

	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL is empty, integration test skipped")
	}

	if db == nil {
		var err error
		db, err = Connect()
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		repo = New(db)
	}

	for _, file := range []string{"schema.sql", "seed.sql"} {
		text, err := os.ReadFile("../../db/" + file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if _, err := db.Exec(string(text)); err != nil {
			t.Fatalf("exec %s: %v", file, err)
		}
	}

	return context.Background()
}

func checkStock(t *testing.T, bookID int) int {
	t.Helper()
	var s int
	row := db.QueryRow("SELECT stock FROM books WHERE id = $1", bookID)
	if err := row.Scan(&s); err != nil {
		t.Fatalf("read stock: %v", err)
	}
	return s
}

func countOrders(t *testing.T) int {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM orders").Scan(&count); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	return count
}

func TestGet(t *testing.T) {
	ctx := setup(t)
	book, err := repo.Get(ctx, 4)

	if err != nil {
		t.Errorf("Get: %v", err)
	}

	if book.Title != "Emma" || book.Stock != 4 {
		t.Errorf("want = Emma stock 4, got = %v %v", book.Title, book.Stock)
	}
}

func TestGetNotFound(t *testing.T) {
	ctx := setup(t)
	_, err := repo.Get(ctx, 99)

	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("want ErrNotFound, got = %v", err)
	}
}

func TestPlaceInvalid(t *testing.T) {
	ctx := setup(t)

	_, errQty0 := repo.Place(ctx, 1, []store.ItemInput{{BookID: 4, Qty: 0}})
	if !errors.Is(errQty0, store.ErrInvalid) {
		t.Errorf("want ErrInvalid, got: %v", errQty0)
	}
	_, errNil := repo.Place(ctx, 1, nil)
	if !errors.Is(errNil, store.ErrInvalid) {
		t.Errorf("want ErrInvalid, got: %v", errNil)
	}
}

func TestPlaceOneItem(t *testing.T) {
	ctx := setup(t)

	orderID, err := repo.Place(ctx, 1, []store.ItemInput{{BookID: 4, Qty: 1}})
	if err != nil {
		t.Errorf("got: %v", err)
	}
	var customerId int
	if err := db.QueryRow("SELECT customer_id FROM orders WHERE id = $1", orderID).Scan(&customerId); err != nil {
		t.Errorf("read customer_id %v", err)
	}
	if customerId != 1 {
		t.Errorf("want customer_id = 1, got customer_id = %d", customerId)

	}
	becomesStock := checkStock(t, 4)
	if orderID <= 0 || becomesStock != 3 {
		t.Errorf("want = orderID > 0, stock = 3, got = orderID=%d, stock=%d", orderID, becomesStock)
	}
	var qty, price int
	err = db.QueryRow("SELECT qty, unit_price_cents FROM order_items WHERE order_id = $1 AND book_id = 4", orderID).Scan(&qty, &price)
	if err != nil {
		t.Errorf("got: db query err %v", err)
	}
	if qty != 1 || price != 1000 {
		t.Errorf("want qty=1 and unit_price_cents=1000, got qty=%d and unit_price_cents=%d", qty, price)
	}
}

func TestPlaceUnavailableItems(t *testing.T) {
	ctx := setup(t)
	before := countOrders(t)

	_, err := repo.Place(ctx, 1, []store.ItemInput{{BookID: 4, Qty: 99}})
	if !errors.Is(err, store.ErrUnavailable) {
		t.Errorf("got = %v, want = %v", err, store.ErrUnavailable)
	}
	if got := checkStock(t, 4); got != 4 {
		t.Errorf("stock = %d, want = 4 (unchanged)", got)
	}

	after := countOrders(t)
	if before != after {
		t.Errorf("orders = %d, want = %d (rollback)", after, before)
	}
}

func TestPlaceEmptyItems(t *testing.T) {
	ctx := setup(t)
	before := countOrders(t)

	_, err := repo.Place(ctx, 1, []store.ItemInput{})
	if !errors.Is(err, store.ErrInvalid) {
		t.Errorf("got = %v, want = %v", err, store.ErrInvalid)
	}
	if got := checkStock(t, 4); got != 4 {
		t.Errorf("stock = %d, want = 4 (unchanged)", got)
	}

	after := countOrders(t)
	if before != after {
		t.Errorf("orders = %d, want = %d (rollback)", after, before)
	}
}

func TestUnknownBook(t *testing.T) {
	ctx := setup(t)
	before := countOrders(t)

	_, err := repo.Place(ctx, 1, []store.ItemInput{{BookID: 99, Qty: 1}})
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("got = %v, want = %v", err, store.ErrNotFound)
	}
	if got := checkStock(t, 4); got != 4 {
		t.Errorf("stock = %d, want = 4 (unchanged)", got)
	}

	after := countOrders(t)
	if before != after {
		t.Errorf("orders = %d, want = %d (rollback)", after, before)
	}
}

func TestPlaceAtomicity(t *testing.T) {
	ctx := setup(t)
	ordersBefore := countOrders(t)
	stockBefore := checkStock(t, 4)

	_, err := repo.Place(ctx, 1, []store.ItemInput{{BookID: 4, Qty: 1}, {BookID: 99, Qty: 1}})
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("want ErrorNotFound, got=%v", err)
	}

	ordersAfter := countOrders(t)
	stockAfter := checkStock(t, 4)

	if ordersBefore != ordersAfter || stockBefore != stockAfter {
		t.Errorf("atomicity doesnt work: ordersBefore=%d ordersAfter=%d, stockBefore=%d stockAfter=%d", ordersBefore, ordersAfter, stockBefore, stockAfter)
	}
}

func TestUpdateStock(t *testing.T) {
	ctx := setup(t)

	err := repo.UpdateStock(ctx, 4, 12)
	if err != nil {
		t.Fatalf("got: %v", err)
	}

	if got := checkStock(t, 4); got != 12 {
		t.Errorf("stock = %d, want = 12", got)
	}
}

func TestUpdateStockNegative(t *testing.T) {
	ctx := setup(t)

	err := repo.UpdateStock(ctx, 4, -12)
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("got %v, want ErrInvalid", err)
	}
}

func TestUpdateStockNotFound(t *testing.T) {
	ctx := setup(t)

	err := repo.UpdateStock(ctx, 99, 2)
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestListGenre(t *testing.T) {
	ctx := setup(t)

	list, err := repo.List(ctx, "mystery")

	if err != nil {
		t.Errorf("got: %v", err)
	}

	if len(list) != 2 {
		t.Errorf("want len=2, got len=%d: list=%+v", len(list), list)
	}
}

func TestListAll(t *testing.T) {
	ctx := setup(t)

	list, err := repo.List(ctx, "")

	if err != nil {
		t.Errorf("got: %v", err)
	}

	if len(list) != 8 {
		t.Errorf("want len=8, got len=%d: list=%+v", len(list), list)
	}
}
