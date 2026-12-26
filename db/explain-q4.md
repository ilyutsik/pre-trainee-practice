EXPLAIN SELECT
b.id,
b.title,
COALESCE(SUM(oi.qty), 0) AS copies
FROM books b
LEFT JOIN order_items oi ON b.id = oi.book_id
GROUP BY b.id
ORDER BY copies DESC, b.id ASC;

WITHOUT idx_order_items_book_id

                                     QUERY PLAN                                     
------------------------------------------------------------------------------------
Sort  (cost=110.21..112.01 rows=720 width=44)
Sort Key: (COALESCE(sum(oi.qty), '0'::bigint)) DESC, b.id
->  HashAggregate  (cost=68.84..76.04 rows=720 width=44)
Group Key: b.id
->  Hash Right Join  (cost=26.20..59.59 rows=1850 width=40)
Hash Cond: (oi.book_id = b.id)
->  Seq Scan on order_items oi  (cost=0.00..28.50 rows=1850 width=8)
->  Hash  (cost=17.20..17.20 rows=720 width=36)
->  Seq Scan on books b  (cost=0.00..17.20 rows=720 width=36)
(9 rows)

List of indexes
Schema |          Name          | Type  | Owner |    Table    
--------+------------------------+-------+-------+-------------
public | authors_name_key       | index | app   | authors
public | authors_pkey           | index | app   | authors
public | books_pkey             | index | app   | books
public | customers_email_key    | index | app   | customers
public | customers_pkey         | index | app   | customers
public | idx_books_author_id    | index | app   | books
public | idx_books_genre        | index | app   | books
public | idx_orders_created_at  | index | app   | orders
public | idx_orders_customer_id | index | app   | orders
public | order_items_pkey       | index | app   | order_items
public | orders_pkey            | index | app   | orders
public | uq_author_id_title     | index | app   | books
(12 rows)

||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||||

WITH idx_order_items_book_id

                                     QUERY PLAN                                     
------------------------------------------------------------------------------------
Sort  (cost=110.21..112.01 rows=720 width=44)
Sort Key: (COALESCE(sum(oi.qty), '0'::bigint)) DESC, b.id
->  HashAggregate  (cost=68.84..76.04 rows=720 width=44)
Group Key: b.id
->  Hash Right Join  (cost=26.20..59.59 rows=1850 width=40)
Hash Cond: (oi.book_id = b.id)
->  Seq Scan on order_items oi  (cost=0.00..28.50 rows=1850 width=8)
->  Hash  (cost=17.20..17.20 rows=720 width=36)
->  Seq Scan on books b  (cost=0.00..17.20 rows=720 width=36)
(9 rows)
List of indexes
Schema |          Name           | Type  | Owner |    Table    
--------+-------------------------+-------+-------+-------------
public | authors_name_key        | index | app   | authors
public | authors_pkey            | index | app   | authors
public | books_pkey              | index | app   | books
public | customers_email_key     | index | app   | customers
public | customers_pkey          | index | app   | customers
public | idx_books_author_id     | index | app   | books
public | idx_books_genre         | index | app   | books
public | idx_order_items_book_id | index | app   | order_items
public | idx_orders_created_at   | index | app   | orders
public | idx_orders_customer_id  | index | app   | orders
public | order_items_pkey        | index | app   | order_items
public | orders_pkey             | index | app   | orders
public | uq_author_id_title      | index | app   | books
(13 rows)

Both plans are identical: a Seq Scan on order_items and on books, a Hash Right Join, and the same total cost of
110.21..112.01, so the new index was not used. This query has no filter and must read every order_items row to
compute SUM(qty) per book, so a full sequential read is the cheapest option, and a hash join does not use an index
on the join column anyway. On a tiny table everything fits in one or two pages, so a sequential scan is cheaper than
reading an index page plus a table page. The index would start to matter on a large order_items table with a selective
query such as WHERE book_id = 5, or when the planner switches to a Nested Loop join.
