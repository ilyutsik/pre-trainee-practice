SELECT
    to_char(o.created_at AT TIME ZONE 'UTC', 'YYYY-MM') AS year_month,
    SUM(oi.qty * oi.unit_price_cents) AS REVENUE_CENTS
FROM order_items AS oi
JOIN orders AS o ON oi.order_id = o.id
GROUP BY year_month
ORDER BY year_month;

SELECT
    c.id AS customer_id,
    c.name,
    SUM(oi.unit_price_cents * oi.qty) AS spend_cents
FROM orders o
JOIN order_items oi ON o.id = oi.order_id
JOIN customers c ON o.customer_id = c.id
GROUP BY c.id
ORDER BY spend_cents DESC, c.id ASC;

SELECT id, title
FROM books b
LEFT JOIN order_items oi ON b.id = oi.book_id
WHERE oi.book_id IS NUll;

ANALYZE;
SELECT
    b.id,
    b.title,
    COALESCE(SUM(oi.qty), 0) AS copies
FROM books b
LEFT JOIN order_items oi ON b.id = oi.book_id
GROUP BY b.id, b.title
ORDER BY copies DESC, b.id ASC;

SELECT
    a.name AS author,
    SUM(qty * unit_price_cents) AS revenue_cents
FROM authors a
JOIN books b ON a.id = b.author_id
JOIN order_items oi ON b.id = oi.book_id
GROUP BY author
ORDER BY revenue_cents DESC, author ASC;
