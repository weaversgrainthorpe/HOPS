-- Written for HOPS's import tests (Task 166): a Heimdall 2.8.4 database (items and item_tag only) whose
-- app addresses carry a password or key (dummies, each containing "SECRET"). The test builds app.sqlite
-- from this file; the import strips each one and lists the tile by name.
CREATE TABLE "items" ("id" integer primary key autoincrement not null, "title" varchar not null, "colour" varchar, "icon" varchar, "url" varchar not null, "description" text, "pinned" tinyint(1) not null default '0', "order" integer not null default '0', "deleted_at" datetime, "created_at" datetime, "updated_at" datetime, "type" integer not null default '0', "user_id" integer not null default '1', "class" varchar, "appid" varchar, "appdescription" text, "role" text);
CREATE TABLE "item_tag" ("item_id" integer not null, "tag_id" integer not null, "created_at" datetime, "updated_at" datetime);
INSERT INTO items (id, title, colour, url, pinned, "order", type) VALUES (0, 'app.dashboard', '#161b1f', '', 1, 0, 1);
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (10, 'Sonarr', '#222222', 'https://x:SECRET-HEIMDB-PW@sonarr.example.com/?api_token=SECRET-HEIMDB-TOKEN&view=1', 1, 0, 0, 'null');
INSERT INTO items (id, title, colour, url, pinned, "order", type, appid) VALUES (11, 'Plain', '#222222', 'https://plain.example.com/', 1, 1, 0, 'null');
INSERT INTO item_tag (item_id, tag_id) VALUES (10, 0), (11, 0);
