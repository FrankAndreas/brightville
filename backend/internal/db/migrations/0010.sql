
ALTER TABLE writing_keys ADD COLUMN day TEXT NOT NULL DEFAULT '';
UPDATE writing_keys SET day = date('now', 'localtime');
