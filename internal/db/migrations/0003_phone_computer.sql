-- The kind "person" became two. The page called it "phone or computer"; whoever chose it by hand gets "phone", both are recorded alike.
UPDATE devices SET kind = 'phone' WHERE kind = 'person';
UPDATE settings SET value = json_remove(json_set(value, '$.phone', json_extract(value, '$.person'), '$.computer', json_extract(value, '$.person')), '$.person')
WHERE key = 'levels' AND json_extract(value, '$.person') IS NOT NULL;
