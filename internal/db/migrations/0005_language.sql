-- Messages and dashboards got a language, English by default. An installation from before goes on in German, as it did.
INSERT INTO settings (key, value) SELECT 'language', '"de"' WHERE EXISTS (SELECT 1 FROM devices) ON CONFLICT DO NOTHING;
