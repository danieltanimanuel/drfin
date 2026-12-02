-- Find the internal ID from the gmail by seeking the internal date close to email received time
delete from transactions
where id = 3210; 

delete from processed_gmail_messages
where id = 3384;

update last_email
set internal_date  = 1796212670000 - 1
where owner_id = 1;