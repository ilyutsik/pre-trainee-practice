package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/ilyutsik/pre-trainee-practice/internal/store"
)

type Repo struct {
	db *sql.DB
}

func New(db *sql.DB) *Repo {
	return &Repo{db: db}
}

var (
	_ store.BookRepository  = (*Repo)(nil)
	_ store.OrderRepository = (*Repo)(nil)
)

func (r *Repo) Get(ctx context.Context, id int) (store.Book, error) {
	var book store.Book
	row := r.db.QueryRowContext(ctx,
		"SELECT id, author_id, title, year, genre, price_cents, stock FROM books WHERE id = $1", id)
	if err := row.Scan(&book.ID, &book.AuthorID, &book.Title, &book.Year, &book.Genre, &book.PriceCents, &book.Stock); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return book, fmt.Errorf("get %d; %w", id, store.ErrNotFound)
		}
		return book, fmt.Errorf("book %d; %w", id, err)
	}
	return book, nil
}

func (r *Repo) List(ctx context.Context, genre string) ([]store.Book, error) {
	books := make([]store.Book, 0, 5)

	rows, err := r.db.QueryContext(ctx,
		"SELECT id, author_id, title, year, genre, price_cents, stock FROM books WHERE ($1::text = '' OR genre = $1) ORDER BY id", genre)
	if err != nil {
		return nil, fmt.Errorf("list %s; %w", genre, err)
	}
	defer rows.Close()
	for rows.Next() {
		var book store.Book
		if err := rows.Scan(&book.ID, &book.AuthorID, &book.Title, &book.Year, &book.Genre, &book.PriceCents, &book.Stock); err != nil {
			return nil, fmt.Errorf("list %s; %w", genre, err)
		}
		books = append(books, book)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list %s; %w", genre, err)
	}
	return books, nil
}

func (r *Repo) UpdateStock(ctx context.Context, id int, stock int) error {
	if stock < 0 {
		return fmt.Errorf("update stock %d; %w", id, store.ErrInvalid)
	}

	res, err := r.db.ExecContext(ctx, "UPDATE books SET stock = $1 WHERE id = $2", stock, id)
	if err != nil {
		return fmt.Errorf("update stock %d; %w", id, err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("update stock %d; %w", id, store.ErrNotFound)
	}
	return nil
}

func (r *Repo) Place(ctx context.Context, customerID int, items []store.ItemInput) (orderID int, err error) {
	if len(items) == 0 {
		return 0, fmt.Errorf("place; %w, items empty", store.ErrInvalid)
	}
	for _, item := range items {
		if item.Qty < 1 {
			return 0, fmt.Errorf("place; %w, qty < 1", store.ErrInvalid)
		}
	}
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b store.ItemInput) int {
		return cmp.Compare(a.BookID, b.BookID)
	})
	for i := 1; i < len(sorted); i++ {
		if sorted[i-1].BookID == sorted[i].BookID {
			return 0, fmt.Errorf("place; %w, duplicate book %d", store.ErrInvalid, sorted[i].BookID)
		}
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("place; %w", err)
	}
	defer tx.Rollback()

	err = tx.QueryRowContext(ctx, "INSERT INTO orders (customer_id, created_at) VALUES ($1, now()) RETURNING id", customerID).Scan(&orderID)
	if err != nil {
		return 0, fmt.Errorf("place; %w, error create order", err)
	}

	for _, item := range sorted {
		var book store.Book
		row := tx.QueryRowContext(ctx,
			"SELECT id, author_id, title, year, genre, price_cents, stock FROM books WHERE id = $1 FOR UPDATE", item.BookID)
		if err := row.Scan(&book.ID, &book.AuthorID, &book.Title, &book.Year, &book.Genre, &book.PriceCents, &book.Stock); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("get %d; %w", item.BookID, store.ErrNotFound)
			}
			return 0, fmt.Errorf("book %d; %w", item.BookID, err)
		}

		if book.Stock < item.Qty {
			return 0, fmt.Errorf("place; %w, stock < qty", store.ErrUnavailable)
		}
		_, err = tx.ExecContext(ctx, "UPDATE books SET stock = stock - $1 WHERE id = $2", item.Qty, book.ID)
		if err != nil {
			return 0, fmt.Errorf("place; %w, error update stock %d", err, book.ID)
		}

		_, err = tx.ExecContext(ctx, "INSERT INTO order_items (order_id, book_id, qty, unit_price_cents) VALUES ($1, $2, $3, $4)", orderID, book.ID, item.Qty, book.PriceCents)
		if err != nil {
			return 0, fmt.Errorf("place; %w, error create order_items", err)
		}
	}

	err = tx.Commit()
	if err != nil {
		return 0, fmt.Errorf("place; commit: %w", err)
	}
	return orderID, nil
}
