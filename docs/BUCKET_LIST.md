# Bucket list

Menu `/dashboard?view=bucket`: things to buy or do. Code in `app/bucketlist`, table `bucket_items` (`resources/SQL/bucket_list.sql`).

- **Category** (what it is): Priority, Holiday, Nice to have.
- **Stage** (why not yet): `Saving`, `Waiting` (can buy, not now), then `Bought` or `Dropped`.
- **Soon will buy** is not stored: an open item dated within 60 days, or overdue (`soonDays` in `service.go`). It is shown there instead of in its stage's section.
- **Owner:** `owner_id` NULL means the whole family; those items show for every owner.
- **Goal:** an item can link to one goal and a goal to one item. Saved money is the goal's total over all owners. Buying or dropping an item removes the link, so the goal can be reused; reopening does not restore it.
- **Save per month:** price minus saved, over the calendar months until the date, rounded up to the cent. Needs a price and a date that has not passed.
- Totals cover open items with a price and ignore the category filter. "Soon will buy" overlaps the other totals.
- Marking an item bought creates no transaction and changes no balance.

Routes: `GET /bucket-list[?owner=<id>]`, `POST /bucket-list`, `PUT /bucket-list/{id}` (open items only), `PUT /bucket-list/{id}/stage`.
