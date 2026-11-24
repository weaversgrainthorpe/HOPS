-- Written for HOPS's import tests (Task 151): a Heimdall 2.8.4 database (its items and item_tag
-- tables only) with good apps around ones whose address HOPS can't open, two tags with their own
-- colours, one tag (Hidden) that Heimdall didn't show (pinned 0), and one more such tag (Phantom)
-- whose only app is left out, so it makes no folder. The test builds app.sqlite from this file.
CREATE TABLE "items" ("id" integer primary key autoincrement not null, "title" varchar not null, "colour" varchar, "icon" varchar, "url" varchar not null, "description" text, "pinned" tinyint(1) not null default '0', "order" integer not null default '0', "deleted_at" datetime, "created_at" datetime, "updated_at" datetime, "type" integer not null default '0', "user_id" integer not null default '1', "class" varchar, "appid" varchar, "appdescription" text, "role" text);
CREATE TABLE "item_tag" ("item_id" integer not null, "tag_id" integer not null, "created_at" datetime, "updated_at" datetime);
INSERT INTO items (id, title, colour, url, pinned, "order", type) VALUES (0, 'app.dashboard', '#161b1f', '', 1, 0, 1);
INSERT INTO items (id, title, colour, url, pinned, "order", type) VALUES (1, 'Apps', '#2a9d8f', 'apps', 1, 0, 1);
INSERT INTO items (id, title, colour, url, pinned, "order", type) VALUES (2, 'Hidden', '#e76f51', 'hidden', 0, 1, 1);
INSERT INTO items (id, title, colour, url, pinned, "order", type) VALUES (3, 'Unused hidden', '#000000', 'unused', 0, 2, 1);
INSERT INTO items (id, title, colour, url, pinned, "order", type) VALUES (4, 'Phantom', '#123456', 'phantom', 0, 3, 1);
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (15, 'Phantom app', '#222222', 'ssh phantom', 1, 5, 0, 'null');
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (10, 'Good one', '#222222', 'https://one.example.lan', 1, 0, 0, 'null');
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (11, 'Copy SSH command', '#222222', 'ssh admin@198.51.100.5', 1, 1, 0, 'null');
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (12, 'Good two', '#222222', 'https://two.example.lan', 1, 2, 0, 'null');
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (13, 'Script', '#222222', 'javascript:alert(1)', 1, 3, 0, 'null');
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (14, 'Secret', '#222222', 'https://secret.example.lan', 1, 4, 0, 'null');
INSERT INTO item_tag (item_id, tag_id) VALUES (10, 0), (11, 0), (12, 1), (13, 1), (14, 2), (15, 4);
