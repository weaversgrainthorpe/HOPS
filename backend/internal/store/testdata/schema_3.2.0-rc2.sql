-- The tables and indexes of HOPS 3.2.0-rc2, exactly as it makes them. Never change this file: a backup made by rc2 or
-- a later 3.2.0 test copy holds these texts, and Restore refuses a backup whose texts aren't the ones HOPS makes
-- (backup_shape.go). TestTheTablesAreThoseOfRC2 compares them with today's.

CREATE TABLE dashboards (
  id TEXT PRIMARY KEY CONSTRAINT "dashboards.id: 1 to 100 characters" CHECK (length(id) BETWEEN 1 AND 100),
  name TEXT NOT NULL CONSTRAINT "dashboards.name: not blank" CHECK (length(trim(name)) > 0),
  path TEXT NOT NULL UNIQUE CONSTRAINT "dashboards.path: one leading slash, then the rest" CHECK (path GLOB '/?*' AND path NOT GLOB '//*'), -- "/" is HOPS's own home; one part only, as the route opens it (rule below)
  position INTEGER NOT NULL UNIQUE CONSTRAINT "dashboards.position: at least 0" CHECK (position >= 0),
  revision INTEGER NOT NULL CONSTRAINT "dashboards.revision: at least 1" CHECK (revision >= 1),
  admin_only INTEGER NOT NULL DEFAULT 0 CONSTRAINT "dashboards.admin_only: 0 or 1" CHECK (admin_only IN (0, 1)),
  new_item_size TEXT CONSTRAINT "dashboards.new_item_size: one of small, smallplus, medium, mediumplus, large" CHECK (new_item_size IN ('small', 'smallplus', 'medium', 'mediumplus', 'large')),
  header_left TEXT CONSTRAINT "dashboards.header_left: one of own, none" CHECK (header_left IN ('own', 'none')),
  header_left_text TEXT CONSTRAINT "dashboards.header_left_text: not empty" CHECK (length(header_left_text) > 0),
  header_title TEXT CONSTRAINT "dashboards.header_title: one of own, none" CHECK (header_title IN ('own', 'none')),
  header_title_text TEXT CONSTRAINT "dashboards.header_title_text: not empty" CHECK (length(header_title_text) > 0),
  status_checks_enabled INTEGER CONSTRAINT "dashboards.status_checks_enabled: empty to follow the global setting, or 0 to turn checks off" CHECK (status_checks_enabled IS NULL OR status_checks_enabled = 0), -- empty or 0 only: a dashboard can turn checks off, never on against the global setting
  status_interval_minutes INTEGER CONSTRAINT "dashboards.status_interval_minutes: from 1 to 1440" CHECK (status_interval_minutes BETWEEN 1 AND 1440),
  status_timeout_seconds INTEGER CONSTRAINT "dashboards.status_timeout_seconds: from 1 to 120" CHECK (status_timeout_seconds BETWEEN 1 AND 120),
  edit_idle_minutes INTEGER CONSTRAINT "dashboards.edit_idle_minutes: from 0 to 1440" CHECK (edit_idle_minutes BETWEEN 0 AND 1440),
  animated_folder_backgrounds INTEGER CONSTRAINT "dashboards.animated_folder_backgrounds: 0 or 1" CHECK (animated_folder_backgrounds IN (0, 1)),
  CONSTRAINT "dashboards: header_left_text set exactly when header_left is own" CHECK ((header_left IS 'own') = (header_left_text IS NOT NULL)),
  CONSTRAINT "dashboards: header_title_text set exactly when header_title is own" CHECK ((header_title IS 'own') = (header_title_text IS NOT NULL)),
  CONSTRAINT "dashboards: a path is one part, as the route opens it" CHECK (path NOT GLOB '/*/*')
) STRICT;

CREATE TABLE tabs (
  id TEXT PRIMARY KEY CONSTRAINT "tabs.id: 1 to 100 characters" CHECK (length(id) BETWEEN 1 AND 100),
  dashboard_id TEXT NOT NULL REFERENCES dashboards(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CONSTRAINT "tabs.position: at least 0" CHECK (position >= 0),
  name TEXT NOT NULL, -- blank allowed: shown as "Untitled", as in 3.1
  icon_choice TEXT CONSTRAINT "tabs.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  icon_backing TEXT CONSTRAINT "tabs.icon_backing: a colour, #rgb or #rrggbb in lower case" CHECK (icon_backing GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR icon_backing GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  colour TEXT CONSTRAINT "tabs.colour: a colour, #rgb or #rrggbb in lower case" CHECK (colour GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR colour GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  opacity REAL CONSTRAINT "tabs.opacity: from 0 to 1" CHECK (opacity BETWEEN 0 AND 1),
  text_opacity REAL CONSTRAINT "tabs.text_opacity: from 0 to 1" CHECK (text_opacity BETWEEN 0 AND 1),
  icon_opacity REAL CONSTRAINT "tabs.icon_opacity: from 0 to 1" CHECK (icon_opacity BETWEEN 0 AND 1),
  text_colour TEXT CONSTRAINT "tabs.text_colour: one of light, dark" CHECK (text_colour IN ('light', 'dark')),
  stops_status_checks INTEGER NOT NULL DEFAULT 0 CONSTRAINT "tabs.stops_status_checks: 0 or 1" CHECK (stops_status_checks IN (0, 1)),
  UNIQUE (dashboard_id, position),
  CONSTRAINT "tabs: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "tabs: no icon background or icon opacity without an icon" CHECK (icon_choice IS 'icon' OR (icon_backing IS NULL AND icon_opacity IS NULL))
) STRICT;

CREATE TABLE items (
  id TEXT PRIMARY KEY CONSTRAINT "items.id: 1 to 100 characters" CHECK (length(id) BETWEEN 1 AND 100),
  kind TEXT NOT NULL CONSTRAINT "items.kind: one of folder, link, note, script" CHECK (kind IN ('folder', 'link', 'note', 'script')), -- its own kind's row is written in the same save; reading refuses an item without one
  tab_id TEXT REFERENCES tabs(id) ON DELETE CASCADE,
  parent_folder_id TEXT REFERENCES folders(item_id) ON DELETE CASCADE, -- never itself (rule below); a deeper loop: the save writes the tree nested, and Check database finds one
  position INTEGER NOT NULL CONSTRAINT "items.position: at least 0" CHECK (position >= 0),
  x INTEGER CONSTRAINT "items.x: from 0 to 47" CHECK (x BETWEEN 0 AND 47),
  y INTEGER CONSTRAINT "items.y: at least 0" CHECK (y >= 0),
  size TEXT CONSTRAINT "items.size: one of small, smallplus, medium, mediumplus, large" CHECK (size IN ('small', 'smallplus', 'medium', 'mediumplus', 'large')),
  name TEXT NOT NULL, -- blank allowed: shown as "Untitled", as in 3.1
  description TEXT,
  icon_choice TEXT CONSTRAINT "items.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  icon_backing TEXT CONSTRAINT "items.icon_backing: a colour, #rgb or #rrggbb in lower case" CHECK (icon_backing GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR icon_backing GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  colour TEXT CONSTRAINT "items.colour: a colour, #rgb or #rrggbb in lower case" CHECK (colour GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR colour GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  opacity REAL CONSTRAINT "items.opacity: from 0 to 1" CHECK (opacity BETWEEN 0 AND 1),
  text_opacity REAL CONSTRAINT "items.text_opacity: from 0 to 1" CHECK (text_opacity BETWEEN 0 AND 1),
  icon_opacity REAL CONSTRAINT "items.icon_opacity: from 0 to 1" CHECK (icon_opacity BETWEEN 0 AND 1),
  text_colour TEXT CONSTRAINT "items.text_colour: one of light, dark" CHECK (text_colour IN ('light', 'dark')),
  UNIQUE (tab_id, position),
  UNIQUE (parent_folder_id, position),
  UNIQUE (id, kind),
  CONSTRAINT "items: exactly one parent, a tab or a folder" CHECK ((tab_id IS NULL) <> (parent_folder_id IS NULL)),
  CONSTRAINT "items: x and y set exactly for an item on a tab" CHECK ((tab_id IS NULL) = (x IS NULL) AND (tab_id IS NULL) = (y IS NULL)),
  CONSTRAINT "items: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "items: no icon background or icon opacity without an icon" CHECK (kind = 'folder' OR icon_choice IS 'icon' OR (icon_choice IS NULL AND kind IN ('link', 'script')) OR (icon_backing IS NULL AND icon_opacity IS NULL)),
  CONSTRAINT "items: a folder is never its own parent" CHECK (parent_folder_id IS NOT id)
) STRICT;

CREATE TABLE folders (
  item_id TEXT PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'folder' CONSTRAINT "folders.kind: one of folder" CHECK (kind IN ('folder')),
  open INTEGER NOT NULL CONSTRAINT "folders.open: 0 or 1" CHECK (open IN (0, 1)),
  open_w INTEGER CONSTRAINT "folders.open_w: from 1 to 48" CHECK (open_w BETWEEN 1 AND 48),
  open_h INTEGER CONSTRAINT "folders.open_h: at least 1" CHECK (open_h >= 1),
  content_size TEXT CONSTRAINT "folders.content_size: one of small, smallplus, medium, mediumplus, large" CHECK (content_size IN ('small', 'smallplus', 'medium', 'mediumplus', 'large')),
  item_sizing TEXT CONSTRAINT "folders.item_sizing: one of one, own" CHECK (item_sizing IN ('one', 'own')),
  max_cols INTEGER CONSTRAINT "folders.max_cols: from 1 to 12" CHECK (max_cols BETWEEN 1 AND 12),
  max_rows INTEGER CONSTRAINT "folders.max_rows: from 1 to 12" CHECK (max_rows BETWEEN 1 AND 12),
  shape TEXT CONSTRAINT "folders.shape: one of rounded, simple-tab, folder-flat, folder-paper, folder-outline, folder-cartoon, folder-open" CHECK (shape IN ('rounded', 'simple-tab', 'folder-flat', 'folder-paper', 'folder-outline', 'folder-cartoon', 'folder-open')),
  tab_position TEXT CONSTRAINT "folders.tab_position: one of left, centre, right" CHECK (tab_position IN ('left', 'centre', 'right')),
  minimised_icon TEXT CONSTRAINT "folders.minimised_icon: one of contents, contents9, own" CHECK (minimised_icon IN ('contents', 'contents9', 'own')),
  show_title INTEGER NOT NULL DEFAULT 1 CONSTRAINT "folders.show_title: 0 or 1" CHECK (show_title IN (0, 1)),
  stops_status_checks INTEGER NOT NULL DEFAULT 0 CONSTRAINT "folders.stops_status_checks: 0 or 1" CHECK (stops_status_checks IN (0, 1)),
  FOREIGN KEY (item_id, kind) REFERENCES items(id, kind) ON DELETE CASCADE,
  CONSTRAINT "folders: open_w and open_h set together" CHECK ((open_w IS NULL) = (open_h IS NULL)),
  CONSTRAINT "folders: max_cols and max_rows set together" CHECK ((max_cols IS NULL) = (max_rows IS NULL)),
  CONSTRAINT "folders: a tab position only on a shape with a tab" CHECK (tab_position IS NULL OR (shape IS NOT NULL AND shape IN ('simple-tab', 'folder-flat', 'folder-paper', 'folder-outline', 'folder-cartoon', 'folder-open')))
) STRICT;

CREATE TABLE link_tiles (
  item_id TEXT PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'link' CONSTRAINT "link_tiles.kind: one of link" CHECK (kind IN ('link')),
  url TEXT CONSTRAINT "link_tiles.url: not empty" CHECK (length(url) > 0),
  away_url TEXT CONSTRAINT "link_tiles.away_url: not empty" CHECK (length(away_url) > 0),
  open_mode TEXT CONSTRAINT "link_tiles.open_mode: one of newtab, sametab, iframe, popup" CHECK (open_mode IN ('newtab', 'sametab', 'iframe', 'popup')),
  status_check INTEGER NOT NULL DEFAULT 0 CONSTRAINT "link_tiles.status_check: 0 or 1" CHECK (status_check IN (0, 1)),
  check_timeout_seconds INTEGER CONSTRAINT "link_tiles.check_timeout_seconds: from 1 to 120" CHECK (check_timeout_seconds BETWEEN 1 AND 120), -- 1 to 120 seconds, the same limit as the dashboard's and the global wait
  check_must_contain TEXT CONSTRAINT "link_tiles.check_must_contain: not empty" CHECK (length(check_must_contain) > 0),
  FOREIGN KEY (item_id, kind) REFERENCES items(id, kind) ON DELETE CASCADE
) STRICT;

CREATE TABLE link_tile_up_codes (
  item_id TEXT NOT NULL REFERENCES link_tiles(item_id) ON DELETE CASCADE,
  from_code INTEGER NOT NULL CONSTRAINT "link_tile_up_codes.from_code: from 100 to 599" CHECK (from_code BETWEEN 100 AND 599), -- typed codes run 100 to 599, as released; a code a server sent may be 100 to 999
  to_code INTEGER NOT NULL CONSTRAINT "link_tile_up_codes.to_code: from 100 to 599" CHECK (to_code BETWEEN 100 AND 599),
  PRIMARY KEY (item_id, from_code),
  CONSTRAINT "link_tile_up_codes: from_code no more than to_code" CHECK (from_code <= to_code)
) STRICT;

CREATE TABLE note_tiles (
  item_id TEXT PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'note' CONSTRAINT "note_tiles.kind: one of note" CHECK (kind IN ('note')),
  shape TEXT CONSTRAINT "note_tiles.shape: one of plain, speech, thought, sticky, pinned, taped, index-card" CHECK (shape IN ('plain', 'speech', 'thought', 'sticky', 'pinned', 'taped', 'index-card')),
  pin TEXT CONSTRAINT "note_tiles.pin: one of push, round, flat, tack" CHECK (pin IN ('push', 'round', 'flat', 'tack')),
  pin_colour TEXT CONSTRAINT "note_tiles.pin_colour: a colour, #rgb or #rrggbb in lower case" CHECK (pin_colour GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR pin_colour GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  pin_metal TEXT CONSTRAINT "note_tiles.pin_metal: one of brass, silver" CHECK (pin_metal IN ('brass', 'silver')),
  pin_place TEXT CONSTRAINT "note_tiles.pin_place: one of centre, left, right" CHECK (pin_place IN ('centre', 'left', 'right')),
  droops INTEGER NOT NULL DEFAULT 0 CONSTRAINT "note_tiles.droops: 0 or 1" CHECK (droops IN (0, 1)),
  tape TEXT CONSTRAINT "note_tiles.tape: one of top, top-corners, corners" CHECK (tape IN ('top', 'top-corners', 'corners')),
  tail TEXT CONSTRAINT "note_tiles.tail: one of left, centre, right" CHECK (tail IN ('left', 'centre', 'right')),
  fold TEXT CONSTRAINT "note_tiles.fold: one of right, left" CHECK (fold IN ('right', 'left')),
  wide_w INTEGER CONSTRAINT "note_tiles.wide_w: from 1 to 48" CHECK (wide_w BETWEEN 1 AND 48),
  wide_h INTEGER CONSTRAINT "note_tiles.wide_h: at least 1" CHECK (wide_h >= 1),
  FOREIGN KEY (item_id, kind) REFERENCES items(id, kind) ON DELETE CASCADE,
  CONSTRAINT "note_tiles: wide_w and wide_h set together" CHECK ((wide_w IS NULL) = (wide_h IS NULL)),
  CONSTRAINT "note_tiles: a pin, its colour, metal and place, and a droop only on a pinned note" CHECK (shape IS 'pinned' OR (pin IS NULL AND pin_colour IS NULL AND pin_metal IS NULL AND pin_place IS NULL AND droops = 0)),
  CONSTRAINT "note_tiles: a droop only with the pin at the left or right" CHECK (droops = 0 OR pin_place IS 'left' OR pin_place IS 'right'),
  CONSTRAINT "note_tiles: tape only on a taped note" CHECK (shape IS 'taped' OR tape IS NULL),
  CONSTRAINT "note_tiles: a tail only on a speech or thought bubble" CHECK (shape IS 'speech' OR shape IS 'thought' OR tail IS NULL),
  CONSTRAINT "note_tiles: a fold only on a sticky note" CHECK (shape IS 'sticky' OR fold IS NULL)
) STRICT;

CREATE TABLE script_tiles (
  item_id TEXT PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'script' CONSTRAINT "script_tiles.kind: one of script" CHECK (kind IN ('script')),
  helper_id TEXT NOT NULL REFERENCES helpers(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  script_name TEXT NOT NULL CONSTRAINT "script_tiles.script_name: 1 to 200 characters, not only spaces, with no slash or backslash" CHECK (length(script_name) BETWEEN 1 AND 200 AND length(trim(script_name)) > 0 AND instr(script_name, '/') = 0 AND instr(script_name, '\') = 0),
  show_output INTEGER NOT NULL DEFAULT 1 CONSTRAINT "script_tiles.show_output: 0 or 1" CHECK (show_output IN (0, 1)),
  when_clicked TEXT NOT NULL DEFAULT 'run' CONSTRAINT "script_tiles.when_clicked: one of run, confirm" CHECK (when_clicked IN ('run', 'confirm')),
  stop_after_minutes INTEGER CONSTRAINT "script_tiles.stop_after_minutes: from 1 to 10080" CHECK (stop_after_minutes BETWEEN 1 AND 10080),
  signed_in_only INTEGER NOT NULL DEFAULT 1 CONSTRAINT "script_tiles.signed_in_only: 0 or 1" CHECK (signed_in_only IN (0, 1)),
  FOREIGN KEY (item_id, kind) REFERENCES items(id, kind) ON DELETE CASCADE
) STRICT;

CREATE TABLE picture_files (
  sha256 TEXT PRIMARY KEY CONSTRAINT "picture_files.sha256: 64 lower-case hex digits" CHECK (length(sha256) = 64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
  media_type TEXT NOT NULL CONSTRAINT "picture_files.media_type: one of image/png, image/jpeg, image/gif, image/webp, image/svg+xml, video/mp4, video/webm" CHECK (media_type IN ('image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/svg+xml', 'video/mp4', 'video/webm')),
  bytes INTEGER NOT NULL CONSTRAINT "picture_files.bytes: at least 1" CHECK (bytes >= 1),
  added_at INTEGER NOT NULL -- milliseconds since 1970-01-01 UTC
) STRICT;

CREATE TABLE icons (
  id INTEGER PRIMARY KEY,
  builtin_key TEXT UNIQUE CONSTRAINT "icons.builtin_key: a set and a name, with no slash or backslash, e.g. mdi:home" CHECK (builtin_key GLOB '?*:?*' AND builtin_key NOT GLOB '*[/\]*'), -- never a web address: every picture HOPS shows is its own copy
  picture_sha256 TEXT UNIQUE REFERENCES picture_files(sha256) ON DELETE RESTRICT,
  name TEXT CONSTRAINT "icons.name: not blank" CHECK (length(trim(name)) > 0),
  category_id INTEGER REFERENCES icon_categories(id) ON DELETE RESTRICT, -- RESTRICT both ways with icon_categories.icon_id: a delete moves or clears first
  added_by TEXT CONSTRAINT "icons.added_by: one of upload, address, discovery" CHECK (added_by IN ('upload', 'address', 'discovery')),
  added_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  CONSTRAINT "icons: a built-in or a picture of yours, never both or neither" CHECK ((builtin_key IS NULL) <> (picture_sha256 IS NULL)),
  CONSTRAINT "icons: a built-in has no origin; yours always has one" CHECK ((added_by IS NULL) = (builtin_key IS NOT NULL)),
  CONSTRAINT "icons: yours always has a name and a category" CHECK (picture_sha256 IS NULL OR (name IS NOT NULL AND category_id IS NOT NULL))
) STRICT;

CREATE TABLE backgrounds (
  id INTEGER PRIMARY KEY,
  builtin_key TEXT UNIQUE CONSTRAINT "backgrounds.builtin_key: preset: and a name" CHECK (builtin_key GLOB 'preset:?*'),
  picture_sha256 TEXT UNIQUE REFERENCES picture_files(sha256) ON DELETE RESTRICT,
  name TEXT CONSTRAINT "backgrounds.name: not blank" CHECK (length(trim(name)) > 0),
  category_id INTEGER REFERENCES background_categories(id) ON DELETE RESTRICT,
  added_by TEXT CONSTRAINT "backgrounds.added_by: one of upload, address" CHECK (added_by IN ('upload', 'address')),
  added_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  CONSTRAINT "backgrounds: a built-in or a picture of yours, never both or neither" CHECK ((builtin_key IS NULL) <> (picture_sha256 IS NULL)),
  CONSTRAINT "backgrounds: a built-in has no origin; yours always has one" CHECK ((added_by IS NULL) = (builtin_key IS NOT NULL)),
  CONSTRAINT "backgrounds: yours always has a name and a category" CHECK (picture_sha256 IS NULL OR (name IS NOT NULL AND category_id IS NOT NULL))
) STRICT;

CREATE TABLE icon_categories ( -- one definition for all 3 category lists, so each foreign key points at its own list
  id INTEGER PRIMARY KEY,
  builtin_key TEXT UNIQUE, -- a key from HOPS's own list, written only for a key HOPS knows: no shape rule
  name TEXT CONSTRAINT "icon_categories.name: not blank" CHECK (length(trim(name)) > 0),
  icon_choice TEXT CONSTRAINT "icon_categories.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- RESTRICT both ways with icons.category_id: a delete moves or clears first; no index on purpose
  position INTEGER UNIQUE CONSTRAINT "icon_categories.position: at least 0" CHECK (position >= 0),
  CONSTRAINT "icon_categories: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "icon_categories: yours always has a name and a place" CHECK (builtin_key IS NOT NULL OR (name IS NOT NULL AND position IS NOT NULL))
) STRICT;

CREATE TABLE background_categories ( -- one definition for all 3 category lists, so each foreign key points at its own list
  id INTEGER PRIMARY KEY,
  builtin_key TEXT UNIQUE, -- a key from HOPS's own list, written only for a key HOPS knows: no shape rule
  name TEXT CONSTRAINT "background_categories.name: not blank" CHECK (length(trim(name)) > 0),
  icon_choice TEXT CONSTRAINT "background_categories.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  position INTEGER UNIQUE CONSTRAINT "background_categories.position: at least 0" CHECK (position >= 0),
  CONSTRAINT "background_categories: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "background_categories: yours always has a name and a place" CHECK (builtin_key IS NOT NULL OR (name IS NOT NULL AND position IS NOT NULL))
) STRICT;

CREATE TABLE discovery_categories ( -- one definition for all 3 category lists, so each foreign key points at its own list
  id INTEGER PRIMARY KEY,
  builtin_key TEXT UNIQUE, -- a key from HOPS's own list, written only for a key HOPS knows: no shape rule
  name TEXT CONSTRAINT "discovery_categories.name: not blank" CHECK (length(trim(name)) > 0),
  icon_choice TEXT CONSTRAINT "discovery_categories.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  position INTEGER UNIQUE CONSTRAINT "discovery_categories.position: at least 0" CHECK (position >= 0),
  CONSTRAINT "discovery_categories: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "discovery_categories: yours always has a name and a place" CHECK (builtin_key IS NOT NULL OR (name IS NOT NULL AND position IS NOT NULL))
) STRICT;

CREATE TABLE background_choices (
  id INTEGER PRIMARY KEY,
  dashboard_id TEXT UNIQUE REFERENCES dashboards(id) ON DELETE CASCADE,
  tab_id TEXT UNIQUE REFERENCES tabs(id) ON DELETE CASCADE,
  folder_id TEXT UNIQUE REFERENCES folders(item_id) ON DELETE CASCADE,
  kind TEXT NOT NULL CONSTRAINT "background_choices.kind: one of colour, picture, slideshow" CHECK (kind IN ('colour', 'picture', 'slideshow')), -- a slideshow's pictures are rows in slideshow_pictures; the save refuses a slideshow with none
  colour TEXT CONSTRAINT "background_choices.colour: a colour, #rgb or #rrggbb in lower case" CHECK (colour GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR colour GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  picture_id INTEGER REFERENCES backgrounds(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  opacity REAL CONSTRAINT "background_choices.opacity: from 0 to 1" CHECK (opacity BETWEEN 0 AND 1),
  fit TEXT CONSTRAINT "background_choices.fit: one of cover, contain, fill" CHECK (fit IN ('cover', 'contain', 'fill')),
  overlay_opacity REAL CONSTRAINT "background_choices.overlay_opacity: from 0 to 1" CHECK (overlay_opacity BETWEEN 0 AND 1), -- overlay and blur are allowed on a colour background too (owner ruling 2026-11-30)
  overlay_blur INTEGER CONSTRAINT "background_choices.overlay_blur: from 0 to 20" CHECK (overlay_blur BETWEEN 0 AND 20),
  slide_seconds INTEGER CONSTRAINT "background_choices.slide_seconds: at least 1" CHECK (slide_seconds >= 1),
  transition TEXT CONSTRAINT "background_choices.transition: one of crossfade, slide, slide-up, slide-down, zoom, zoom-out, fade-black, blur, flip, swirl, wipe, curtain, circle, diamond, dissolve, flash, glitch, kenburns, none, random" CHECK (transition IN ('crossfade', 'slide', 'slide-up', 'slide-down', 'zoom', 'zoom-out', 'fade-black', 'blur', 'flip', 'swirl', 'wipe', 'curtain', 'circle', 'diamond', 'dissolve', 'flash', 'glitch', 'kenburns', 'none', 'random')),
  transition_seconds REAL CONSTRAINT "background_choices.transition_seconds: from 0.5 to 5" CHECK (transition_seconds BETWEEN 0.5 AND 5),
  CONSTRAINT "background_choices: exactly one of a dashboard, a tab or a folder" CHECK ((dashboard_id IS NOT NULL) + (tab_id IS NOT NULL) + (folder_id IS NOT NULL) = 1),
  CONSTRAINT "background_choices: colour set exactly for a colour background" CHECK ((kind = 'colour') = (colour IS NOT NULL)),
  CONSTRAINT "background_choices: picture_id set exactly for a picture background" CHECK ((kind = 'picture') = (picture_id IS NOT NULL)),
  CONSTRAINT "background_choices: no fit on a colour background" CHECK (kind <> 'colour' OR fit IS NULL),
  CONSTRAINT "background_choices: slide time and transition only on a slideshow" CHECK (kind = 'slideshow' OR (slide_seconds IS NULL AND transition IS NULL AND transition_seconds IS NULL)),
  CONSTRAINT "background_choices: a folder's background is never a colour" CHECK (folder_id IS NULL OR kind <> 'colour')
) STRICT;

CREATE TABLE slideshow_pictures (
  choice_id INTEGER NOT NULL REFERENCES background_choices(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CONSTRAINT "slideshow_pictures.position: from 0 to 199" CHECK (position BETWEEN 0 AND 199),
  picture_id INTEGER NOT NULL REFERENCES backgrounds(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  PRIMARY KEY (choice_id, position)
) STRICT;

CREATE TABLE tile_status (
  item_id TEXT PRIMARY KEY REFERENCES link_tiles(item_id) ON DELETE CASCADE,
  checked_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  response_ms INTEGER CONSTRAINT "tile_status.response_ms: at least 0" CHECK (response_ms >= 0),
  outcome TEXT NOT NULL CONSTRAINT "tile_status.outcome: one of ok, timeout, refused, code, text-missing, tls, name, name-lookup, not-web, bad-address, blocked, redirect-blocked, too-many-redirects, redirect-not-web, read-failed, reset, unreachable, unknown" CHECK (outcome IN ('ok', 'timeout', 'refused', 'code', 'text-missing', 'tls', 'name', 'name-lookup', 'not-web', 'bad-address', 'blocked', 'redirect-blocked', 'too-many-redirects', 'redirect-not-web', 'read-failed', 'reset', 'unreachable', 'unknown')),
  http_code INTEGER CONSTRAINT "tile_status.http_code: from 100 to 999" CHECK (http_code BETWEEN 100 AND 999), -- a code a server sent: 100 to 999 (typed up codes stop at 599)
  failing_since_at INTEGER, -- milliseconds since 1970-01-01 UTC
  sent_to TEXT CONSTRAINT "tile_status.sent_to: 1 to 300 characters" CHECK (length(sent_to) BETWEEN 1 AND 300), -- a server's redirect, kept as sent
  CONSTRAINT "tile_status: failing_since_at only while the check fails" CHECK (failing_since_at IS NULL OR outcome <> 'ok'),
  CONSTRAINT "tile_status: sent_to only on a connection that failed where a redirect sent it" CHECK (sent_to IS NULL OR outcome IN ('timeout', 'refused', 'reset', 'unreachable', 'name', 'name-lookup', 'read-failed', 'unknown')),
  CONSTRAINT "tile_status: an HTTP code only when the outcome is ok or code" CHECK (http_code IS NULL OR outcome IN ('ok', 'code')),
  CONSTRAINT "tile_status: an HTTP code always with the outcome code" CHECK (outcome <> 'code' OR http_code IS NOT NULL)
) STRICT;

CREATE TABLE settings (
  id INTEGER PRIMARY KEY CONSTRAINT "settings.id: one row only, id 1" CHECK (id = 1),
  server_port INTEGER CONSTRAINT "settings.server_port: from 1 to 65535" CHECK (server_port BETWEEN 1 AND 65535),
  server_listen TEXT CONSTRAINT "settings.server_listen: one of all, local" CHECK (server_listen IN ('all', 'local')),
  log_level TEXT CONSTRAINT "settings.log_level: one of debug, info, warn, error" CHECK (log_level IN ('debug', 'info', 'warn', 'error')),
  login_rate_limit_per_min INTEGER CONSTRAINT "settings.login_rate_limit_per_min: from 1 to 1000" CHECK (login_rate_limit_per_min BETWEEN 1 AND 1000),
  session_lifetime_hours INTEGER CONSTRAINT "settings.session_lifetime_hours: from 1 to 43800" CHECK (session_lifetime_hours BETWEEN 1 AND 43800),
  session_idle_hours INTEGER CONSTRAINT "settings.session_idle_hours: from 0 to 8760" CHECK (session_idle_hours BETWEEN 0 AND 8760),
  edit_idle_minutes INTEGER CONSTRAINT "settings.edit_idle_minutes: from 0 to 1440" CHECK (edit_idle_minutes BETWEEN 0 AND 1440),
  status_checks_enabled INTEGER CONSTRAINT "settings.status_checks_enabled: 0 or 1" CHECK (status_checks_enabled IN (0, 1)),
  status_interval_minutes INTEGER CONSTRAINT "settings.status_interval_minutes: from 1 to 1440" CHECK (status_interval_minutes BETWEEN 1 AND 1440),
  status_timeout_seconds INTEGER CONSTRAINT "settings.status_timeout_seconds: from 1 to 120" CHECK (status_timeout_seconds BETWEEN 1 AND 120),
  status_dead_after_hours INTEGER CONSTRAINT "settings.status_dead_after_hours: from 1 to 8760" CHECK (status_dead_after_hours BETWEEN 1 AND 8760),
  upload_max_import_bytes INTEGER CONSTRAINT "settings.upload_max_import_bytes: from 1048576 to 209715200" CHECK (upload_max_import_bytes BETWEEN 1048576 AND 209715200),
  upload_max_background_bytes INTEGER CONSTRAINT "settings.upload_max_background_bytes: from 1048576 to 104857600" CHECK (upload_max_background_bytes BETWEEN 1048576 AND 104857600),
  upload_max_icon_bytes INTEGER CONSTRAINT "settings.upload_max_icon_bytes: from 1048576 to 10485760" CHECK (upload_max_icon_bytes BETWEEN 1048576 AND 10485760),
  upload_max_backup_bytes INTEGER CONSTRAINT "settings.upload_max_backup_bytes: from 1048576 to 1073741824" CHECK (upload_max_backup_bytes BETWEEN 1048576 AND 1073741824),
  backup_count INTEGER CONSTRAINT "settings.backup_count: from 3 to 1000" CHECK (backup_count BETWEEN 3 AND 1000),
  http_read_header_timeout_seconds INTEGER CONSTRAINT "settings.http_read_header_timeout_seconds: from 1 to 3600" CHECK (http_read_header_timeout_seconds BETWEEN 1 AND 3600),
  http_read_timeout_seconds INTEGER CONSTRAINT "settings.http_read_timeout_seconds: from 1 to 3600" CHECK (http_read_timeout_seconds BETWEEN 1 AND 3600),
  http_write_timeout_seconds INTEGER CONSTRAINT "settings.http_write_timeout_seconds: from 1 to 3600" CHECK (http_write_timeout_seconds BETWEEN 1 AND 3600),
  http_idle_timeout_seconds INTEGER CONSTRAINT "settings.http_idle_timeout_seconds: from 1 to 3600" CHECK (http_idle_timeout_seconds BETWEEN 1 AND 3600),
  discovery_max_parallel_probes INTEGER CONSTRAINT "settings.discovery_max_parallel_probes: from 1 to 1024" CHECK (discovery_max_parallel_probes BETWEEN 1 AND 1024),
  discovery_per_host_timeout_seconds INTEGER CONSTRAINT "settings.discovery_per_host_timeout_seconds: from 1 to 60" CHECK (discovery_per_host_timeout_seconds BETWEEN 1 AND 60),
  discovery_max_scan_minutes INTEGER CONSTRAINT "settings.discovery_max_scan_minutes: from 1 to 240" CHECK (discovery_max_scan_minutes BETWEEN 1 AND 240),
  discovery_domain TEXT CONSTRAINT "settings.discovery_domain: not empty" CHECK (length(discovery_domain) > 0),
  animated_folder_backgrounds INTEGER CONSTRAINT "settings.animated_folder_backgrounds: 0 or 1" CHECK (animated_folder_backgrounds IN (0, 1)),
  animations TEXT CONSTRAINT "settings.animations: one of off, on, always" CHECK (animations IN ('off', 'on', 'always')),
  signed_out_buttons INTEGER CONSTRAINT "settings.signed_out_buttons: 0 or 1" CHECK (signed_out_buttons IN (0, 1)),
  sticky_bars INTEGER CONSTRAINT "settings.sticky_bars: 0 or 1" CHECK (sticky_bars IN (0, 1)),
  date_style TEXT CONSTRAINT "settings.date_style: one of named, numeric, iso, us" CHECK (date_style IN ('named', 'numeric', 'iso', 'us')),
  time_zone TEXT CONSTRAINT "settings.time_zone: not empty" CHECK (length(time_zone) > 0),
  syslog_server TEXT CONSTRAINT "settings.syslog_server: not empty" CHECK (length(syslog_server) > 0),
  syslog_port INTEGER CONSTRAINT "settings.syslog_port: from 1 to 65535" CHECK (syslog_port BETWEEN 1 AND 65535),
  syslog_protocol TEXT CONSTRAINT "settings.syslog_protocol: one of udp, tcp, tls" CHECK (syslog_protocol IN ('udp', 'tcp', 'tls')),
  syslog_min_level TEXT CONSTRAINT "settings.syslog_min_level: one of debug, info, warn, error" CHECK (syslog_min_level IN ('debug', 'info', 'warn', 'error')),
  helpers_address TEXT CONSTRAINT "settings.helpers_address: not empty" CHECK (length(helpers_address) > 0)
) STRICT;

CREATE TABLE trusted_proxies (
  cidr TEXT PRIMARY KEY CONSTRAINT "trusted_proxies.cidr: 3 to 49 characters" CHECK (length(cidr) BETWEEN 3 AND 49) -- only its length here: the setting checks each range before the list is saved
) STRICT;

CREATE TABLE host_names (
  name TEXT PRIMARY KEY CONSTRAINT "host_names.name: 1 to 255 characters" CHECK (length(name) BETWEEN 1 AND 255) -- only its length here: the setting checks each name before the list is saved
) STRICT;

CREATE TABLE syslog_certificates (
  position INTEGER PRIMARY KEY CONSTRAINT "syslog_certificates.position: at least 0" CHECK (position >= 0),
  pem TEXT NOT NULL CONSTRAINT "syslog_certificates.pem: a certificate, from -----BEGIN CERTIFICATE-----" CHECK (pem GLOB '-----BEGIN CERTIFICATE-----*')
) STRICT;

CREATE TABLE backup_picture_sets (
  id INTEGER PRIMARY KEY
) STRICT;

CREATE TABLE backup_set_pictures (
  set_id INTEGER NOT NULL REFERENCES backup_picture_sets(id) ON DELETE CASCADE,
  picture_sha256 TEXT NOT NULL REFERENCES picture_files(sha256) ON DELETE RESTRICT,
  PRIMARY KEY (set_id, picture_sha256)
) STRICT;
CREATE INDEX backup_set_pictures_by_picture ON backup_set_pictures(picture_sha256);

CREATE TABLE backups (
  id INTEGER PRIMARY KEY,
  file_name TEXT NOT NULL UNIQUE CONSTRAINT "backups.file_name: hops-backup-<time>.db.gz or .db" CHECK (file_name GLOB 'hops-backup-*.db.gz' OR file_name GLOB 'hops-backup-*.db'),
  made_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  added_at INTEGER, -- milliseconds since 1970-01-01 UTC
  reason TEXT NOT NULL CONSTRAINT "backups.reason: one of startup, before-save, by-you, added, before-restore, before-factory-reset, before-upgrade" CHECK (reason IN ('startup', 'before-save', 'by-you', 'added', 'before-restore', 'before-factory-reset', 'before-upgrade')),
  upgrade_to TEXT CONSTRAINT "backups.upgrade_to: not empty" CHECK (length(upgrade_to) > 0),
  before_change TEXT CONSTRAINT "backups.before_change: 1 to 300 characters" CHECK (length(before_change) BETWEEN 1 AND 300),
  pinned INTEGER NOT NULL CONSTRAINT "backups.pinned: 0 or 1" CHECK (pinned IN (0, 1)),
  made_without_check INTEGER NOT NULL DEFAULT 0 CONSTRAINT "backups.made_without_check: 0 or 1" CHECK (made_without_check IN (0, 1)),
  made_at_unknown INTEGER NOT NULL DEFAULT 0 CONSTRAINT "backups.made_at_unknown: 0 or 1" CHECK (made_at_unknown IN (0, 1)),
  damaged_at INTEGER, -- milliseconds since 1970-01-01 UTC
  damage_detail TEXT,
  bytes INTEGER NOT NULL CONSTRAINT "backups.bytes: at least 1" CHECK (bytes >= 1),
  content_sha256 TEXT NOT NULL CONSTRAINT "backups.content_sha256: 64 lower-case hex digits" CHECK (length(content_sha256) = 64 AND content_sha256 NOT GLOB '*[^0-9a-f]*'),
  picture_set_id INTEGER NOT NULL REFERENCES backup_picture_sets(id) ON DELETE RESTRICT,
  CONSTRAINT "backups: upgrade_to only on a before-upgrade backup" CHECK (upgrade_to IS NULL OR reason = 'before-upgrade'),
  CONSTRAINT "backups: before_change only on a backup before a change, or one added from a file" CHECK (before_change IS NULL OR reason IN ('before-save', 'added')),
  CONSTRAINT "backups: added_at set exactly for an added backup" CHECK ((reason = 'added') = (added_at IS NOT NULL)),
  CONSTRAINT "backups: made_at_unknown only on an added backup" CHECK (made_at_unknown = 0 OR reason = 'added'),
  CONSTRAINT "backups: damaged_at and damage_detail set together" CHECK ((damaged_at IS NULL) = (damage_detail IS NULL))
) STRICT;
CREATE INDEX backups_by_picture_set ON backups(picture_set_id);

CREATE TABLE backup_picture_names (
  backup_id INTEGER NOT NULL REFERENCES backups(id) ON DELETE CASCADE,
  path TEXT NOT NULL CONSTRAINT "backup_picture_names.path: not blank" CHECK (length(trim(path)) > 0),
  picture_sha256 TEXT NOT NULL CONSTRAINT "backup_picture_names.picture_sha256: 64 lower-case hex digits" CHECK (length(picture_sha256) = 64 AND picture_sha256 NOT GLOB '*[^0-9a-f]*'), -- no foreign key: it may name a picture not in HOPS, which a restore lists as missing
  PRIMARY KEY (backup_id, path)
) STRICT;

CREATE TABLE db_health (
  id INTEGER PRIMARY KEY CONSTRAINT "db_health.id: one row only, id 1" CHECK (id = 1),
  last_full_check_at INTEGER, -- milliseconds since 1970-01-01 UTC
  last_full_check TEXT CONSTRAINT "db_health.last_full_check: one of sound, damaged, couldnt-check" CHECK (last_full_check IN ('sound', 'damaged', 'couldnt-check')),
  damaged_at INTEGER, -- milliseconds since 1970-01-01 UTC
  damaged_found_by TEXT CONSTRAINT "db_health.damaged_found_by: one of full-check, start-check, backup-check, save-check" CHECK (damaged_found_by IN ('full-check', 'start-check', 'backup-check', 'save-check')),
  damage_detail TEXT,
  CONSTRAINT "db_health: last_full_check_at and last_full_check set together" CHECK ((last_full_check_at IS NULL) = (last_full_check IS NULL)),
  CONSTRAINT "db_health: when, how and what damage was found set together" CHECK ((damaged_at IS NULL) = (damaged_found_by IS NULL) AND (damaged_at IS NULL) = (damage_detail IS NULL))
) STRICT;

CREATE TABLE notices (
  id INTEGER PRIMARY KEY,
  kind TEXT NOT NULL CONSTRAINT "notices.kind: a kind HOPS's code names, starting with a lower-case letter" CHECK (kind GLOB '[a-z]*'),
  subject TEXT,
  raised_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  count INTEGER CONSTRAINT "notices.count: at least 1" CHECK (count >= 1),
  about_at INTEGER, -- milliseconds since 1970-01-01 UTC
  detail TEXT
) STRICT;
CREATE UNIQUE INDEX notices_one_per_kind_subject ON notices(kind, ifnull(subject, ''));

CREATE TABLE notice_items (
  notice_id INTEGER NOT NULL REFERENCES notices(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CONSTRAINT "notice_items.position: at least 0" CHECK (position >= 0),
  subject TEXT NOT NULL,
  kind TEXT NOT NULL CONSTRAINT "notice_items.kind: a fact HOPS's code names, starting with a lower-case letter" CHECK (kind GLOB '[a-z]*'),
  detail TEXT,
  PRIMARY KEY (notice_id, position)
) STRICT;

CREATE TABLE upgrade_changes (
  notice_id INTEGER NOT NULL REFERENCES notices(id) ON DELETE CASCADE,
  seq INTEGER NOT NULL CONSTRAINT "upgrade_changes.seq: at least 0" CHECK (seq >= 0),
  kind TEXT NOT NULL CONSTRAINT "upgrade_changes.kind: one of hidden-value, leftovers, clamped, rounded, colour-written, colour-dropped, folder-colour, folder-colour-dropped, picture-merged, picture-missing, picture-unusable, picture-from-data, outside-copied, outside-removed, outside-built-in, built-in-missing, unknown-value, no-address, old-name, unknown-field, address-given, no-dashboards, size-set, v2-setting, folder-grown, inner-folders-closed, text-colour-shown, script-no-computer, address-has-key, name-too-long, setting-default, settings-at-default, setting-clamped, setting-dropped, backup-number, built-in-kept, category-renamed, entry-merged, entry-dropped, entry-fixed, scans-cleared, not-carried, notice-dropped, old-table-missing, old-table-empty, no-admin, status-fresh, list-picture-missing, list-picture-merged, list-picture-unusable, list-outside-copied, list-outside-removed, list-outside-built-in, picture-use-lost, list-picture-from-data, file-not-kept, old-version-unusable, old-version-missing, old-versions-dropped, backup-pictures-unknown, backup-picture-gone, backup-not-recorded, backup-time, file-not-carried, notice-field-not-carried, attic-list-damaged, notices-damaged, backup-picture-unsure, category-merged, old-notice-ended, backgrounds-list-damaged, backup-unreadable, backup-unchecked, old-file-not-removed, copy-unchecked, copy-not-removed, space-not-given-back, backups-cleaned, backup-not-cleaned" CHECK (kind IN ('hidden-value', 'leftovers', 'clamped', 'rounded', 'colour-written', 'colour-dropped', 'folder-colour', 'folder-colour-dropped', 'picture-merged', 'picture-missing', 'picture-unusable', 'picture-from-data', 'outside-copied', 'outside-removed', 'outside-built-in', 'built-in-missing', 'unknown-value', 'no-address', 'old-name', 'unknown-field', 'address-given', 'no-dashboards', 'size-set', 'v2-setting', 'folder-grown', 'inner-folders-closed', 'text-colour-shown', 'script-no-computer', 'address-has-key', 'name-too-long', 'setting-default', 'settings-at-default', 'setting-clamped', 'setting-dropped', 'backup-number', 'built-in-kept', 'category-renamed', 'entry-merged', 'entry-dropped', 'entry-fixed', 'scans-cleared', 'not-carried', 'notice-dropped', 'old-table-missing', 'old-table-empty', 'no-admin', 'status-fresh', 'list-picture-missing', 'list-picture-merged', 'list-picture-unusable', 'list-outside-copied', 'list-outside-removed', 'list-outside-built-in', 'picture-use-lost', 'list-picture-from-data', 'file-not-kept', 'old-version-unusable', 'old-version-missing', 'old-versions-dropped', 'backup-pictures-unknown', 'backup-picture-gone', 'backup-not-recorded', 'backup-time', 'file-not-carried', 'notice-field-not-carried', 'attic-list-damaged', 'notices-damaged', 'backup-picture-unsure', 'category-merged', 'old-notice-ended', 'backgrounds-list-damaged', 'backup-unreadable', 'backup-unchecked', 'old-file-not-removed', 'copy-unchecked', 'copy-not-removed', 'space-not-given-back', 'backups-cleaned', 'backup-not-cleaned')),
  place_kind TEXT CONSTRAINT "upgrade_changes.place_kind: one of dashboard, folder, link, note, script, tab" CHECK (place_kind IN ('dashboard', 'folder', 'link', 'note', 'script', 'tab')),
  place_id TEXT,
  place_name TEXT,
  place_dashboard TEXT,
  place_tab TEXT,
  place_folder TEXT,
  place_part TEXT CONSTRAINT "upgrade_changes.place_part: one of background, colour-background" CHECK (place_part IN ('background', 'colour-background')),
  field TEXT,
  reason TEXT CONSTRAINT "upgrade_changes.reason: one of address-one-part, address-taken, address-taken-again, address-unusable, appeared-since, bad-port, base-unknown, behind, bubble-only, built-in-gone, built-in-now-yours, category-to-uploads, category-unknown, changed-since, check-off, colour-filled, colour-no-fit, colour-no-pictures, confidence, copy-damaged, copy-missing, date-unreadable, disk-full, droop-centre, earlier-stop, empty-file, empty-signature, favicon-gone, folder-icon-hidden, generic-icon, has-own-colour, icon-colour-gone, icon-unknown, inner-folder-only, items-own-size, left-text-off, missing, name-built-in, name-shortened, name-twice, name-twice-case, no-address, no-icon-on, no-icon-to-show, no-longer-used, no-name, no-picture-chosen, no-record, not-a-file, not-address, not-picture, not-slideshow, note-opens-nothing, note-shows-icon, nothing-used, old-unreadable, opacity-carried, other, own-opacity-kept, picture-icon-shown, picture-one, pinned-only, read-behind, read-check-off, read-crossfade, read-global, read-link, read-open, read-stopped, record-unreadable, refused, refused-redirect, same-network, save, script-runs, second-admin, shape-no-tab, site-error, slide-gone, slideshow-empty, slideshow-own, sticky-only, taped-only, this-start, tile-square, time-from-file, timeout, title-off, too-big, too-many, unknown-background-kind, unknown-setting, unreached, unreadable, unsure, use-behind, vacuum-failed, went-with-colour, zone-unknown" CHECK (reason IN ('address-one-part', 'address-taken', 'address-taken-again', 'address-unusable', 'appeared-since', 'bad-port', 'base-unknown', 'behind', 'bubble-only', 'built-in-gone', 'built-in-now-yours', 'category-to-uploads', 'category-unknown', 'changed-since', 'check-off', 'colour-filled', 'colour-no-fit', 'colour-no-pictures', 'confidence', 'copy-damaged', 'copy-missing', 'date-unreadable', 'disk-full', 'droop-centre', 'earlier-stop', 'empty-file', 'empty-signature', 'favicon-gone', 'folder-icon-hidden', 'generic-icon', 'has-own-colour', 'icon-colour-gone', 'icon-unknown', 'inner-folder-only', 'items-own-size', 'left-text-off', 'missing', 'name-built-in', 'name-shortened', 'name-twice', 'name-twice-case', 'no-address', 'no-icon-on', 'no-icon-to-show', 'no-longer-used', 'no-name', 'no-picture-chosen', 'no-record', 'not-a-file', 'not-address', 'not-picture', 'not-slideshow', 'note-opens-nothing', 'note-shows-icon', 'nothing-used', 'old-unreadable', 'opacity-carried', 'other', 'own-opacity-kept', 'picture-icon-shown', 'picture-one', 'pinned-only', 'read-behind', 'read-check-off', 'read-crossfade', 'read-global', 'read-link', 'read-open', 'read-stopped', 'record-unreadable', 'refused', 'refused-redirect', 'same-network', 'save', 'script-runs', 'second-admin', 'shape-no-tab', 'site-error', 'slide-gone', 'slideshow-empty', 'slideshow-own', 'sticky-only', 'taped-only', 'this-start', 'tile-square', 'time-from-file', 'timeout', 'title-off', 'too-big', 'too-many', 'unknown-background-kind', 'unknown-setting', 'unreached', 'unreadable', 'unsure', 'use-behind', 'vacuum-failed', 'went-with-colour', 'zone-unknown')),
  shows_now TEXT CONSTRAINT "upgrade_changes.shows_now: one of generic-icon, behind, slide-gone, slideshow-empty, nothing-used" CHECK (shows_now IN ('generic-icon', 'behind', 'slide-gone', 'slideshow-empty', 'nothing-used')),
  old_value TEXT, -- written by HOPS only, in one form; its kind's rule is a light check of that form
  old_kind TEXT CONSTRAINT "upgrade_changes.old_kind: one of text, number, yes-no, per-page, size, picture-data, group" CHECK (old_kind IN ('text', 'number', 'yes-no', 'per-page', 'size', 'picture-data', 'group')),
  new_value TEXT, -- written by HOPS only, in one form; its kind's rule is a light check of that form
  new_kind TEXT CONSTRAINT "upgrade_changes.new_kind: one of text, number, yes-no, per-page, size, picture-data, group" CHECK (new_kind IN ('text', 'number', 'yes-no', 'per-page', 'size', 'picture-data', 'group')),
  count INTEGER CONSTRAINT "upgrade_changes.count: at least 1" CHECK (count >= 1),
  detail TEXT,
  shortened INTEGER NOT NULL DEFAULT 0 CONSTRAINT "upgrade_changes.shortened: 0 or 1" CHECK (shortened IN (0, 1)),
  about_at INTEGER, -- milliseconds since 1970-01-01 UTC
  PRIMARY KEY (notice_id, seq),
  CONSTRAINT "upgrade_changes: old_value and old_kind set together" CHECK ((old_value IS NULL) = (old_kind IS NULL)),
  CONSTRAINT "upgrade_changes: a yes/no old_value is true or false" CHECK (old_kind IS NOT 'yes-no' OR old_value IN ('true', 'false')),
  CONSTRAINT "upgrade_changes: a number old_value is a number" CHECK (old_kind IS NOT 'number' OR (old_value GLOB '*[0-9]*' AND old_value NOT GLOB '*[^0-9.eE+-]*')),
  CONSTRAINT "upgrade_changes: a picture-data old_value is a size in bytes" CHECK (old_kind IS NOT 'picture-data' OR (old_value GLOB '[0-9]*' AND old_value NOT GLOB '*[^0-9]*')),
  CONSTRAINT "upgrade_changes: a pair old_value is 2 numbers or -, with a comma" CHECK (old_kind NOT IN ('per-page', 'size') OR (old_value GLOB '?*,?*' AND old_value NOT GLOB '*[^0-9.eE+,-]*' AND old_value NOT GLOB '*,*,*')),
  CONSTRAINT "upgrade_changes: new_value and new_kind set together" CHECK ((new_value IS NULL) = (new_kind IS NULL)),
  CONSTRAINT "upgrade_changes: a yes/no new_value is true or false" CHECK (new_kind IS NOT 'yes-no' OR new_value IN ('true', 'false')),
  CONSTRAINT "upgrade_changes: a number new_value is a number" CHECK (new_kind IS NOT 'number' OR (new_value GLOB '*[0-9]*' AND new_value NOT GLOB '*[^0-9.eE+-]*')),
  CONSTRAINT "upgrade_changes: a picture-data new_value is a size in bytes" CHECK (new_kind IS NOT 'picture-data' OR (new_value GLOB '[0-9]*' AND new_value NOT GLOB '*[^0-9]*')),
  CONSTRAINT "upgrade_changes: a pair new_value is 2 numbers or -, with a comma" CHECK (new_kind NOT IN ('per-page', 'size') OR (new_value GLOB '?*,?*' AND new_value NOT GLOB '*[^0-9.eE+,-]*' AND new_value NOT GLOB '*,*,*'))
) STRICT;

CREATE TABLE upgrade_change_moved (
  notice_id INTEGER NOT NULL,
  seq INTEGER NOT NULL,
  position INTEGER NOT NULL CONSTRAINT "upgrade_change_moved.position: at least 0" CHECK (position >= 0),
  item_id TEXT,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CONSTRAINT "upgrade_change_moved.kind: one of folder, link, note, script" CHECK (kind IN ('folder', 'link', 'note', 'script')),
  x INTEGER NOT NULL CONSTRAINT "upgrade_change_moved.x: at least 0" CHECK (x >= 0),
  y INTEGER NOT NULL CONSTRAINT "upgrade_change_moved.y: at least 0" CHECK (y >= 0),
  FOREIGN KEY (notice_id, seq) REFERENCES upgrade_changes(notice_id, seq) ON DELETE CASCADE,
  PRIMARY KEY (notice_id, seq, position)
) STRICT;

CREATE TABLE once_done (
  name TEXT PRIMARY KEY CONSTRAINT "once_done.name: not empty" CHECK (length(name) > 0),
  done_at INTEGER NOT NULL -- milliseconds since 1970-01-01 UTC
) STRICT;

CREATE TABLE data_facts (
  id INTEGER PRIMARY KEY CONSTRAINT "data_facts.id: one row only, id 1" CHECK (id = 1),
  last_run_version TEXT NOT NULL CONSTRAINT "data_facts.last_run_version: not empty" CHECK (length(last_run_version) > 0),
  status_tracking_since_at INTEGER NOT NULL -- milliseconds since 1970-01-01 UTC
) STRICT;

CREATE TABLE admin (
  id INTEGER PRIMARY KEY CONSTRAINT "admin.id: one row only, id 1" CHECK (id = 1),
  username TEXT NOT NULL CONSTRAINT "admin.username: not empty" CHECK (length(username) > 0),
  password_hash TEXT NOT NULL CONSTRAINT "admin.password_hash: not empty" CHECK (length(password_hash) > 0),
  must_change_password INTEGER NOT NULL CONSTRAINT "admin.must_change_password: 0 or 1" CHECK (must_change_password IN (0, 1))
) STRICT;

CREATE TABLE sessions (
  token_hash BLOB PRIMARY KEY,
  created_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  last_used_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  expires_at INTEGER NOT NULL -- milliseconds since 1970-01-01 UTC
) STRICT;
CREATE INDEX sessions_by_expiry ON sessions(expires_at);

CREATE TABLE server_secrets (
  name TEXT PRIMARY KEY,
  value BLOB NOT NULL,
  created_at INTEGER NOT NULL -- milliseconds since 1970-01-01 UTC
) STRICT;

CREATE TABLE version_check (
  id INTEGER PRIMARY KEY CONSTRAINT "version_check.id: one row only, id 1" CHECK (id = 1),
  last_try_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  last_try TEXT NOT NULL CONSTRAINT "version_check.last_try: one of ok, failed" CHECK (last_try IN ('ok', 'failed')),
  failure_detail TEXT,
  latest_version TEXT,
  latest_url TEXT,
  latest_known_at INTEGER, -- milliseconds since 1970-01-01 UTC
  CONSTRAINT "version_check: failure_detail set exactly when the last try failed" CHECK ((last_try = 'failed') = (failure_detail IS NOT NULL)),
  CONSTRAINT "version_check: latest_version and latest_known_at set together" CHECK ((latest_version IS NULL) = (latest_known_at IS NULL)),
  CONSTRAINT "version_check: latest_version and latest_url set together" CHECK ((latest_version IS NULL) = (latest_url IS NULL))
) STRICT;

CREATE TABLE helpers (
  id TEXT PRIMARY KEY CONSTRAINT "helpers.id: 1 to 64 characters" CHECK (length(id) BETWEEN 1 AND 64),
  name TEXT NOT NULL CONSTRAINT "helpers.name: not blank" CHECK (length(trim(name)) > 0),
  secret_hash BLOB NOT NULL,
  added_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  paired_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  last_seen_at INTEGER, -- milliseconds since 1970-01-01 UTC
  last_hello_at INTEGER, -- milliseconds since 1970-01-01 UTC
  hello_protocol INTEGER CONSTRAINT "helpers.hello_protocol: at least 1" CHECK (hello_protocol >= 1),
  hello_os TEXT,
  hello_arch TEXT,
  hello_version TEXT,
  hello_account TEXT,
  name_shortened INTEGER NOT NULL DEFAULT 0 CONSTRAINT "helpers.name_shortened: 0 or 1" CHECK (name_shortened IN (0, 1)),
  os_shortened INTEGER NOT NULL DEFAULT 0 CONSTRAINT "helpers.os_shortened: 0 or 1" CHECK (os_shortened IN (0, 1)),
  arch_shortened INTEGER NOT NULL DEFAULT 0 CONSTRAINT "helpers.arch_shortened: 0 or 1" CHECK (arch_shortened IN (0, 1)),
  version_shortened INTEGER NOT NULL DEFAULT 0 CONSTRAINT "helpers.version_shortened: 0 or 1" CHECK (version_shortened IN (0, 1)),
  account_shortened INTEGER NOT NULL DEFAULT 0 CONSTRAINT "helpers.account_shortened: 0 or 1" CHECK (account_shortened IN (0, 1)),
  uninstalled_at INTEGER, -- milliseconds since 1970-01-01 UTC
  CONSTRAINT "helpers: last_hello_at and hello_protocol set together" CHECK ((last_hello_at IS NULL) = (hello_protocol IS NULL)),
  CONSTRAINT "helpers: a helper that said hello has connected" CHECK (last_hello_at IS NULL OR last_seen_at IS NOT NULL),
  CONSTRAINT "helpers: an uninstalled helper has connected" CHECK (uninstalled_at IS NULL OR last_seen_at IS NOT NULL)
) STRICT;

CREATE TABLE helper_codes (
  hash BLOB PRIMARY KEY,
  expires_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  used_at INTEGER -- milliseconds since 1970-01-01 UTC
) STRICT;

CREATE TABLE helper_move_keys (
  helper_id TEXT PRIMARY KEY REFERENCES helpers(id) ON DELETE CASCADE,
  public_key BLOB NOT NULL
) STRICT;

CREATE TABLE picture_removals (
  id INTEGER PRIMARY KEY,
  happened_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  event TEXT NOT NULL CONSTRAINT "picture_removals.event: one of upgrade, restore, import" CHECK (event IN ('upgrade', 'restore', 'import')),
  file_name TEXT,
  copied_icons INTEGER NOT NULL CONSTRAINT "picture_removals.copied_icons: at least 0" CHECK (copied_icons >= 0),
  copied_backgrounds INTEGER NOT NULL CONSTRAINT "picture_removals.copied_backgrounds: at least 0" CHECK (copied_backgrounds >= 0),
  CONSTRAINT "picture_removals: file_name set exactly for an import" CHECK ((event = 'import') = (file_name IS NOT NULL))
) STRICT;

CREATE TABLE removed_pictures (
  removal_id INTEGER NOT NULL REFERENCES picture_removals(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CONSTRAINT "removed_pictures.position: at least 0" CHECK (position >= 0),
  kind TEXT NOT NULL CONSTRAINT "removed_pictures.kind: one of icon, background" CHECK (kind IN ('icon', 'background')),
  address TEXT NOT NULL,
  reason TEXT NOT NULL CONSTRAINT "removed_pictures.reason: one of missing, site-error, not-picture, too-big, unreached, timeout, save, refused, refused-redirect, other" CHECK (reason IN ('missing', 'site-error', 'not-picture', 'too-big', 'unreached', 'timeout', 'save', 'refused', 'refused-redirect', 'other')),
  PRIMARY KEY (removal_id, position)
) STRICT;

CREATE TABLE removed_picture_uses (
  removal_id INTEGER NOT NULL,
  position INTEGER NOT NULL,
  use_no INTEGER NOT NULL CONSTRAINT "removed_picture_uses.use_no: at least 0" CHECK (use_no >= 0),
  dashboard TEXT NOT NULL,
  place TEXT NOT NULL,
  dashboard_id TEXT, -- these ids have no foreign key: hints for Locate, read against today's data
  tab_id TEXT,
  item_id TEXT,
  row_table TEXT CONSTRAINT "removed_picture_uses.row_table: one of icon_categories, background_categories, detectors" CHECK (row_table IN ('icon_categories', 'background_categories', 'detectors')),
  row_id INTEGER, -- no foreign key: a hint for Locate, read against today's data
  FOREIGN KEY (removal_id, position) REFERENCES removed_pictures(removal_id, position) ON DELETE CASCADE,
  PRIMARY KEY (removal_id, position, use_no),
  CONSTRAINT "removed_picture_uses: at most one thing" CHECK ((dashboard_id IS NOT NULL) + (tab_id IS NOT NULL) + (item_id IS NOT NULL) + (row_id IS NOT NULL) <= 1),
  CONSTRAINT "removed_picture_uses: row_table and row_id set together" CHECK ((row_table IS NULL) = (row_id IS NULL))
) STRICT;

CREATE TABLE detectors (
  id INTEGER PRIMARY KEY,
  builtin_key TEXT UNIQUE CONSTRAINT "detectors.builtin_key: a namespace and a name, e.g. core/plex" CHECK (builtin_key GLOB '?*/?*'),
  name TEXT CONSTRAINT "detectors.name: not blank" CHECK (length(trim(name)) > 0),
  description TEXT,
  icon_choice TEXT CONSTRAINT "detectors.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  category_id INTEGER REFERENCES discovery_categories(id) ON DELETE RESTRICT,
  url_path TEXT CONSTRAINT "detectors.url_path: not empty" CHECK (length(url_path) > 0), -- "Page to open": the page a found tile opens, added to its address; empty = /
  confidence TEXT CONSTRAINT "detectors.confidence: one of high, medium, low" CHECK (confidence IN ('high', 'medium', 'low')),
  enabled INTEGER NOT NULL DEFAULT 1 CONSTRAINT "detectors.enabled: 0 or 1" CHECK (enabled IN (0, 1)), -- a built-in you only switched off is a thin row: its key and Off, no definition
  changed INTEGER NOT NULL DEFAULT 0 CONSTRAINT "detectors.changed: 0 or 1" CHECK (changed IN (0, 1)),
  based_on_fingerprint TEXT CONSTRAINT "detectors.based_on_fingerprint: 16 lower-case hex digits" CHECK (length(based_on_fingerprint) = 16 AND based_on_fingerprint NOT GLOB '*[^0-9a-f]*'),
  created_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  updated_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  CONSTRAINT "detectors: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "detectors: one of yours holds its own definition" CHECK (builtin_key IS NOT NULL OR (changed = 1 AND name IS NOT NULL)),
  CONSTRAINT "detectors: a fingerprint only on a changed built-in (empty: its origin isn't known)" CHECK (based_on_fingerprint IS NULL OR (changed = 1 AND builtin_key IS NOT NULL)),
  CONSTRAINT "detectors: a built-in's definition only when it is changed" CHECK (builtin_key IS NULL OR changed = 1 OR (name IS NULL AND description IS NULL AND icon_choice IS NULL AND category_id IS NULL AND url_path IS NULL AND confidence IS NULL)),
  CONSTRAINT "detectors: a definition has its confidence" CHECK (changed = 0 OR confidence IS NOT NULL),
  CONSTRAINT "detectors: a changed built-in has its name" CHECK (changed = 0 OR name IS NOT NULL)
) STRICT;

CREATE TABLE detector_ports (
  detector_id INTEGER NOT NULL REFERENCES detectors(id) ON DELETE CASCADE,
  port INTEGER NOT NULL CONSTRAINT "detector_ports.port: from 1 to 65535" CHECK (port BETWEEN 1 AND 65535),
  PRIMARY KEY (detector_id, port)
) STRICT;

CREATE TABLE detector_rules (
  detector_id INTEGER NOT NULL REFERENCES detectors(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CONSTRAINT "detector_rules.kind: one of path, body-contains, title-contains, header-key, body-pattern, title-pattern, header-pattern, cert-name, cert-pattern" CHECK (kind IN ('path', 'body-contains', 'title-contains', 'header-key', 'body-pattern', 'title-pattern', 'header-pattern', 'cert-name', 'cert-pattern')), -- path: "Extra pages to check", asked for only to recognise the app; never where a tile goes
  position INTEGER NOT NULL CONSTRAINT "detector_rules.position: at least 0" CHECK (position >= 0),
  value TEXT NOT NULL CONSTRAINT "detector_rules.value: not empty" CHECK (length(value) > 0),
  PRIMARY KEY (detector_id, kind, position)
) STRICT;

CREATE TABLE scan (
  id INTEGER PRIMARY KEY CONSTRAINT "scan.id: one row only, id 1" CHECK (id = 1),
  source TEXT NOT NULL CONSTRAINT "scan.source: one of network, file" CHECK (source IN ('network', 'file')),
  ranges TEXT CONSTRAINT "scan.ranges: not empty" CHECK (length(ranges) > 0),
  intensity TEXT CONSTRAINT "scan.intensity: one of passive, light, full" CHECK (intensity IN ('passive', 'light', 'full')),
  domain_tried TEXT CONSTRAINT "scan.domain_tried: not empty" CHECK (length(domain_tried) > 0),
  state TEXT NOT NULL CONSTRAINT "scan.state: one of running, complete, cancelled, failed" CHECK (state IN ('running', 'complete', 'cancelled', 'failed')),
  started_at INTEGER NOT NULL, -- milliseconds since 1970-01-01 UTC
  finished_at INTEGER, -- milliseconds since 1970-01-01 UTC
  progress_total INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan.progress_total: at least 0" CHECK (progress_total >= 0),
  progress_done INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan.progress_done: at least 0" CHECK (progress_done >= 0),
  failure TEXT CONSTRAINT "scan.failure: one of invalid-targets, shutdown, time-limit, restarted, stopped, not-started" CHECK (failure IN ('invalid-targets', 'shutdown', 'time-limit', 'restarted', 'stopped', 'not-started')),
  time_limit_minutes INTEGER CONSTRAINT "scan.time_limit_minutes: from 1 to 240" CHECK (time_limit_minutes BETWEEN 1 AND 240),
  warnings_lost INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan.warnings_lost: 0 or 1" CHECK (warnings_lost IN (0, 1)),
  run_token INTEGER NOT NULL,
  file_found INTEGER CONSTRAINT "scan.file_found: at least 0" CHECK (file_found >= 0),
  file_not_read INTEGER CONSTRAINT "scan.file_not_read: at least 0" CHECK (file_not_read >= 0),
  file_nmap_other INTEGER CONSTRAINT "scan.file_nmap_other: at least 0" CHECK (file_nmap_other >= 0),
  file_nmap_skipped INTEGER CONSTRAINT "scan.file_nmap_skipped: at least 0" CHECK (file_nmap_skipped >= 0),
  file_nmap_unreadable INTEGER CONSTRAINT "scan.file_nmap_unreadable: 0 or 1" CHECK (file_nmap_unreadable IN (0, 1)),
  file_caddy_unreadable INTEGER CONSTRAINT "scan.file_caddy_unreadable: 0 or 1" CHECK (file_caddy_unreadable IN (0, 1)),
  file_json_unreadable INTEGER CONSTRAINT "scan.file_json_unreadable: 0 or 1" CHECK (file_json_unreadable IN (0, 1)),
  file_npm_unreadable INTEGER CONSTRAINT "scan.file_npm_unreadable: 0 or 1" CHECK (file_npm_unreadable IN (0, 1)),
  file_caddy_no_sites INTEGER CONSTRAINT "scan.file_caddy_no_sites: 0 or 1" CHECK (file_caddy_no_sites IN (0, 1)),
  file_proxy_not_paired INTEGER CONSTRAINT "scan.file_proxy_not_paired: at least 0" CHECK (file_proxy_not_paired >= 0),
  file_proxy_no_address INTEGER CONSTRAINT "scan.file_proxy_no_address: at least 0" CHECK (file_proxy_no_address >= 0),
  file_proxy_too_deep INTEGER CONSTRAINT "scan.file_proxy_too_deep: at least 0" CHECK (file_proxy_too_deep >= 0),
  file_proxy_sites INTEGER CONSTRAINT "scan.file_proxy_sites: at least 0" CHECK (file_proxy_sites >= 0),
  file_proxy_patterns INTEGER CONSTRAINT "scan.file_proxy_patterns: at least 0" CHECK (file_proxy_patterns >= 0),
  CONSTRAINT "scan: a range and an intensity exactly for a network scan, and Your domain only on one" CHECK ((source = 'network') = (intensity IS NOT NULL AND ranges IS NOT NULL) AND (domain_tried IS NULL OR source = 'network')),
  CONSTRAINT "scan: the file's facts exactly for a check of a file" CHECK ((source = 'file') = (file_found IS NOT NULL) AND (source = 'file') = (file_not_read IS NOT NULL) AND (source = 'file') = (file_nmap_other IS NOT NULL) AND (source = 'file') = (file_nmap_skipped IS NOT NULL) AND (source = 'file') = (file_nmap_unreadable IS NOT NULL) AND (source = 'file') = (file_caddy_unreadable IS NOT NULL) AND (source = 'file') = (file_json_unreadable IS NOT NULL) AND (source = 'file') = (file_npm_unreadable IS NOT NULL) AND (source = 'file') = (file_caddy_no_sites IS NOT NULL) AND (source = 'file') = (file_proxy_not_paired IS NOT NULL) AND (source = 'file') = (file_proxy_no_address IS NOT NULL) AND (source = 'file') = (file_proxy_too_deep IS NOT NULL) AND (source = 'file') = (file_proxy_sites IS NOT NULL) AND (source = 'file') = (file_proxy_patterns IS NOT NULL)),
  CONSTRAINT "scan: finished_at set exactly when the scan isn't running" CHECK ((state = 'running') = (finished_at IS NULL)),
  CONSTRAINT "scan: failure set exactly for a failed scan" CHECK ((state = 'failed') = (failure IS NOT NULL)),
  CONSTRAINT "scan: time_limit_minutes set exactly for a scan that reached its time limit" CHECK ((failure IS 'time-limit') = (time_limit_minutes IS NOT NULL)),
  CONSTRAINT "scan: progress_done no more than progress_total" CHECK (progress_done <= progress_total)
) STRICT;

CREATE TABLE scan_hosts (
  address TEXT PRIMARY KEY CONSTRAINT "scan_hosts.address: not empty" CHECK (length(address) > 0),
  name TEXT CONSTRAINT "scan_hosts.name: not empty" CHECK (length(name) > 0)
) STRICT;

CREATE TABLE scan_results (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- AUTOINCREMENT: an id is never reused, so a page still showing an older scan can't act on a new result
  host TEXT NOT NULL REFERENCES scan_hosts(address) ON DELETE CASCADE,
  port INTEGER CONSTRAINT "scan_results.port: from 1 to 65535" CHECK (port BETWEEN 1 AND 65535),
  url TEXT NOT NULL CONSTRAINT "scan_results.url: not empty" CHECK (length(url) > 0),
  detector_id INTEGER NOT NULL REFERENCES detectors(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  confidence TEXT NOT NULL CONSTRAINT "scan_results.confidence: one of high, medium, low" CHECK (confidence IN ('high', 'medium', 'low')),
  category_id INTEGER REFERENCES discovery_categories(id) ON DELETE RESTRICT,
  name TEXT NOT NULL,
  description TEXT,
  icon_choice TEXT CONSTRAINT "scan_results.icon_choice: one of none, icon" CHECK (icon_choice IN ('none', 'icon')),
  icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  page_icon_url TEXT CONSTRAINT "scan_results.page_icon_url: not empty" CHECK (length(page_icon_url) > 0),
  http_code INTEGER CONSTRAINT "scan_results.http_code: from 100 to 999" CHECK (http_code BETWEEN 100 AND 999), -- a code a server sent: 100 to 999 (typed up codes stop at 599)
  server TEXT,
  name_source TEXT CONSTRAINT "scan_results.name_source: one of app, title, host, address" CHECK (name_source IN ('app', 'title', 'host', 'address')),
  file_address TEXT CONSTRAINT "scan_results.file_address: not empty" CHECK (length(file_address) > 0),
  no_site_name TEXT CONSTRAINT "scan_results.no_site_name: not empty" CHECK (length(no_site_name) > 0),
  internet INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan_results.internet: 0 or 1" CHECK (internet IN (0, 1)),
  cert_not_valid INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan_results.cert_not_valid: 0 or 1" CHECK (cert_not_valid IN (0, 1)),
  path_word INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan_results.path_word: 0 or 1" CHECK (path_word IN (0, 1)),
  choice TEXT NOT NULL DEFAULT 'none' CONSTRAINT "scan_results.choice: one of none, ticked, ignored" CHECK (choice IN ('none', 'ticked', 'ignored')),
  edit_name TEXT CONSTRAINT "scan_results.edit_name: not blank" CHECK (length(trim(edit_name)) > 0),
  edit_url TEXT CONSTRAINT "scan_results.edit_url: not empty" CHECK (length(edit_url) > 0),
  edit_description TEXT,
  edit_icon_choice TEXT CONSTRAINT "scan_results.edit_icon_choice: one of none, icon, page" CHECK (edit_icon_choice IN ('none', 'icon', 'page')),
  edit_icon_id INTEGER REFERENCES icons(id) ON DELETE RESTRICT, -- no index on purpose: small tables, read only to list what uses a row or when a delete checks them
  edit_colour TEXT CONSTRAINT "scan_results.edit_colour: a colour, #rgb or #rrggbb in lower case" CHECK (edit_colour GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR edit_colour GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  edit_opacity REAL CONSTRAINT "scan_results.edit_opacity: from 0 to 1" CHECK (edit_opacity BETWEEN 0 AND 1),
  edit_text_opacity REAL CONSTRAINT "scan_results.edit_text_opacity: from 0 to 1" CHECK (edit_text_opacity BETWEEN 0 AND 1),
  edit_icon_opacity REAL CONSTRAINT "scan_results.edit_icon_opacity: from 0 to 1" CHECK (edit_icon_opacity BETWEEN 0 AND 1),
  edit_text_colour TEXT CONSTRAINT "scan_results.edit_text_colour: one of light, dark" CHECK (edit_text_colour IN ('light', 'dark')),
  edit_icon_backing TEXT CONSTRAINT "scan_results.edit_icon_backing: a colour, #rgb or #rrggbb in lower case" CHECK (edit_icon_backing GLOB '#[0-9a-f][0-9a-f][0-9a-f]' OR edit_icon_backing GLOB '#[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  edit_open_mode TEXT CONSTRAINT "scan_results.edit_open_mode: one of newtab, sametab, iframe, popup" CHECK (edit_open_mode IN ('newtab', 'sametab', 'iframe', 'popup')),
  edit_size TEXT CONSTRAINT "scan_results.edit_size: one of small, smallplus, medium, mediumplus, large" CHECK (edit_size IN ('small', 'smallplus', 'medium', 'mediumplus', 'large')),
  edit_away_url TEXT CONSTRAINT "scan_results.edit_away_url: not empty" CHECK (length(edit_away_url) > 0),
  edit_status_check INTEGER CONSTRAINT "scan_results.edit_status_check: 0 or 1" CHECK (edit_status_check IN (0, 1)),
  edit_check_timeout_seconds INTEGER CONSTRAINT "scan_results.edit_check_timeout_seconds: from 1 to 120" CHECK (edit_check_timeout_seconds BETWEEN 1 AND 120), -- 1 to 120 seconds, the same limit as the dashboard's and the global wait
  edit_check_must_contain TEXT CONSTRAINT "scan_results.edit_check_must_contain: not empty" CHECK (length(edit_check_must_contain) > 0),
  domain_check TEXT CONSTRAINT "scan_results.domain_check: one of same, no-answer, different, redirect, outside, out-of-time, stopped, shared, used-by-port, shared-after-added, not-tried" CHECK (domain_check IN ('same', 'no-answer', 'different', 'redirect', 'outside', 'out-of-time', 'stopped', 'shared', 'used-by-port', 'shared-after-added', 'not-tried')),
  domain_url TEXT,
  domain_address_url TEXT,
  domain_app TEXT,
  domain_error_code INTEGER CONSTRAINT "scan_results.domain_error_code: from 400 to 999" CHECK (domain_error_code BETWEEN 400 AND 999),
  domain_why TEXT CONSTRAINT "scan_results.domain_why: one of bad-port, timeout, name-not-found, blocked, refused, unreachable, closed, closed-no-answer, plain-http, tls, other, name-outside, dns-no-address, dns-not-found, dns-timeout, dns-error" CHECK (domain_why IN ('bad-port', 'timeout', 'name-not-found', 'blocked', 'refused', 'unreachable', 'closed', 'closed-no-answer', 'plain-http', 'tls', 'other', 'name-outside', 'dns-no-address', 'dns-not-found', 'dns-timeout', 'dns-error')),
  domain_target TEXT,
  domain_port INTEGER CONSTRAINT "scan_results.domain_port: from 1 to 65535" CHECK (domain_port BETWEEN 1 AND 65535),
  edited INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan_results.edited: 0 or 1" CHECK (edited IN (0, 1)),
  category_gone INTEGER NOT NULL DEFAULT 0 CONSTRAINT "scan_results.category_gone: 0 or 1" CHECK (category_gone IN (0, 1)),
  CONSTRAINT "scan_results: icon_id set exactly when icon_choice is icon" CHECK ((icon_choice IS 'icon') = (icon_id IS NOT NULL)),
  CONSTRAINT "scan_results: edit_icon_id set exactly when edit_icon_choice is icon" CHECK ((edit_icon_choice IS 'icon') = (edit_icon_id IS NOT NULL)),
  CONSTRAINT "scan_results: the tried link and the row's address link set exactly with a domain check" CHECK ((domain_check IS NULL) = (domain_url IS NULL) AND (domain_check IS NULL) = (domain_address_url IS NULL)),
  CONSTRAINT "scan_results: domain_app only on a different app" CHECK (domain_app IS NULL OR domain_check IS 'different'),
  CONSTRAINT "scan_results: domain_error_code only on a different app nothing named" CHECK (domain_error_code IS NULL OR (domain_check IS 'different' AND domain_app IS NULL)),
  CONSTRAINT "scan_results: domain_why only with no answer" CHECK (domain_why IS NULL OR domain_check IS 'no-answer'),
  CONSTRAINT "scan_results: domain_target only on a redirect" CHECK (domain_target IS NULL OR domain_check IS 'redirect'),
  CONSTRAINT "scan_results: domain_port set exactly for a link another port uses" CHECK ((domain_check IS 'used-by-port') = (domain_port IS NOT NULL)),
  CONSTRAINT "scan_results: a page icon chosen only where the page has one" CHECK (edit_icon_choice IS NOT 'page' OR page_icon_url IS NOT NULL),
  CONSTRAINT "scan_results: category_gone only on a result in Other" CHECK (category_gone = 0 OR category_id IS NULL)
) STRICT;
CREATE UNIQUE INDEX scan_results_one_each ON scan_results(host, ifnull(port, 0), url, detector_id);

CREATE TABLE scan_result_paths (
  result_id INTEGER NOT NULL REFERENCES scan_results(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CONSTRAINT "scan_result_paths.position: at least 0" CHECK (position >= 0),
  url TEXT NOT NULL CONSTRAINT "scan_result_paths.url: not empty" CHECK (length(url) > 0),
  PRIMARY KEY (result_id, position),
  UNIQUE (result_id, url)
) STRICT;

CREATE TABLE scan_result_behind (
  result_id INTEGER NOT NULL REFERENCES scan_results(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CONSTRAINT "scan_result_behind.position: at least 0" CHECK (position >= 0),
  address TEXT NOT NULL CONSTRAINT "scan_result_behind.address: not empty" CHECK (length(address) > 0),
  PRIMARY KEY (result_id, position)
) STRICT;

CREATE TABLE scan_result_up_codes (
  result_id INTEGER NOT NULL REFERENCES scan_results(id) ON DELETE CASCADE,
  from_code INTEGER NOT NULL CONSTRAINT "scan_result_up_codes.from_code: from 100 to 599" CHECK (from_code BETWEEN 100 AND 599), -- typed codes run 100 to 599, as released; a code a server sent may be 100 to 999
  to_code INTEGER NOT NULL CONSTRAINT "scan_result_up_codes.to_code: from 100 to 599" CHECK (to_code BETWEEN 100 AND 599),
  PRIMARY KEY (result_id, from_code),
  CONSTRAINT "scan_result_up_codes: from_code no more than to_code" CHECK (from_code <= to_code)
) STRICT;

CREATE TABLE scan_left_out (
  host TEXT NOT NULL REFERENCES scan_hosts(address) ON DELETE CASCADE,
  port INTEGER NOT NULL CONSTRAINT "scan_left_out.port: from 1 to 65535" CHECK (port BETWEEN 1 AND 65535),
  path TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL CONSTRAINT "scan_left_out.reason: one of not-http, timeout, tls, data, empty, default-page, unfinished, status, redirect, redirect-dead, redirect-odd, two-hops, redirect-same-host, redirect-same-host-closed, host-out-of-time, unjudged" CHECK (reason IN ('not-http', 'timeout', 'tls', 'data', 'empty', 'default-page', 'unfinished', 'status', 'redirect', 'redirect-dead', 'redirect-odd', 'two-hops', 'redirect-same-host', 'redirect-same-host-closed', 'host-out-of-time', 'unjudged')), -- never empty, yet the rules below use the same empty-safe test as columns that may be empty
  http_code INTEGER CONSTRAINT "scan_left_out.http_code: from 100 to 999" CHECK (http_code BETWEEN 100 AND 999), -- a code a server sent: 100 to 999 (typed up codes stop at 599)
  target TEXT CONSTRAINT "scan_left_out.target: not empty" CHECK (length(target) > 0),
  target_port INTEGER CONSTRAINT "scan_left_out.target_port: from 1 to 65535" CHECK (target_port BETWEEN 1 AND 65535),
  fetch_failure TEXT CONSTRAINT "scan_left_out.fetch_failure: one of too-long, closed, tls, other" CHECK (fetch_failure IN ('too-long', 'closed', 'tls', 'other')),
  PRIMARY KEY (host, port, path),
  CONSTRAINT "scan_left_out: http_code set exactly for an answer that isn't a page" CHECK ((reason = 'status') = (http_code IS NOT NULL)),
  CONSTRAINT "scan_left_out: target set exactly for a redirect" CHECK ((coalesce(reason IN ('redirect', 'redirect-same-host', 'redirect-same-host-closed'), 0)) = (target IS NOT NULL)),
  CONSTRAINT "scan_left_out: target_port set exactly for a redirect to the same machine" CHECK ((coalesce(reason IN ('redirect-same-host', 'redirect-same-host-closed'), 0)) = (target_port IS NOT NULL)),
  CONSTRAINT "scan_left_out: fetch_failure set exactly for a page that stopped or a redirect that didn't answer" CHECK ((coalesce(reason IN ('unfinished', 'redirect-dead'), 0)) = (fetch_failure IS NOT NULL))
) STRICT;

CREATE TABLE scan_gateway (
  id INTEGER PRIMARY KEY CONSTRAINT "scan_gateway.id: one row only, id 1" CHECK (id = 1),
  address TEXT CONSTRAINT "scan_gateway.address: not empty" CHECK (length(address) > 0),
  name TEXT CONSTRAINT "scan_gateway.name: not empty" CHECK (length(name) > 0),
  kind TEXT CONSTRAINT "scan_gateway.kind: one of router, docker-host" CHECK (kind IN ('router', 'docker-host')),
  state TEXT NOT NULL CONSTRAINT "scan_gateway.state: one of checked, not-found, excluded, not-checked, skipped, stopped, out-of-time" CHECK (state IN ('checked', 'not-found', 'excluded', 'not-checked', 'skipped', 'stopped', 'out-of-time')),
  problem TEXT CONSTRAINT "scan_gateway.problem: one of no-route, unreadable, unsupported, test-build-off, never-scans, not-home, loopback, listen-only" CHECK (problem IN ('no-route', 'unreadable', 'unsupported', 'test-build-off', 'never-scans', 'not-home', 'loopback', 'listen-only')),
  in_range INTEGER CONSTRAINT "scan_gateway.in_range: 0 or 1" CHECK (in_range IN (0, 1)),
  CONSTRAINT "scan_gateway: problem set exactly when the gateway wasn't found or wasn't checked" CHECK ((state IN ('not-found', 'skipped')) = (problem IS NOT NULL)),
  CONSTRAINT "scan_gateway: an address wherever the state or the problem names one" CHECK (address IS NOT NULL OR NOT (coalesce(state IN ('checked', 'excluded', 'not-checked', 'stopped', 'out-of-time'), 0) OR coalesce(problem IN ('never-scans', 'not-home'), 0)))
) STRICT;

CREATE TABLE scan_gateway_ports (
  position INTEGER PRIMARY KEY CONSTRAINT "scan_gateway_ports.position: at least 0" CHECK (position >= 0),
  port INTEGER NOT NULL UNIQUE CONSTRAINT "scan_gateway_ports.port: from 1 to 65535" CHECK (port BETWEEN 1 AND 65535)
) STRICT;

CREATE TABLE scan_slow_hosts (
  host TEXT PRIMARY KEY REFERENCES scan_hosts(address) ON DELETE CASCADE,
  stopped TEXT CONSTRAINT "scan_slow_hosts.stopped: one of checks, ports" CHECK (stopped IN ('checks', 'ports'))
) STRICT;

CREATE TABLE scan_slow_host_ports (
  host TEXT NOT NULL REFERENCES scan_slow_hosts(host) ON DELETE CASCADE,
  port INTEGER NOT NULL CONSTRAINT "scan_slow_host_ports.port: from 1 to 65535" CHECK (port BETWEEN 1 AND 65535),
  PRIMARY KEY (host, port)
) STRICT;

CREATE TABLE scan_file_entries (
  position INTEGER PRIMARY KEY CONSTRAINT "scan_file_entries.position: at least 0" CHECK (position >= 0),
  file_group TEXT NOT NULL CONSTRAINT "scan_file_entries.file_group: one of same-page, behind, lookup, no-answer, not-page, not-checked, not-read" CHECK (file_group IN ('same-page', 'behind', 'lookup', 'no-answer', 'not-page', 'not-checked', 'not-read')), -- test-build is a reason in 2 groups, at 2 different moments; only a dev test build writes it
  address TEXT NOT NULL CONSTRAINT "scan_file_entries.address: not empty" CHECK (length(address) > 0),
  reason TEXT CONSTRAINT "scan_file_entries.reason: one of copy, too-many, nmap-cap, lookup-failed, name-not-found, no-address, not-looked-up, name-blocked, not-checked, address-limit, test-build, this-computer, turned-off, favourite-script, favourite-list, favourite-browser, favourite-file, favourite-other, favourite-empty, favourite-unreadable, same-page, outside, redirect-no-answer, two-hops, redirect-not-looked-up, other-address, not-found-404, gone-410, into-home, not-http, data, empty, default-page, unfinished, status, redirect, redirect-odd" CHECK (reason IN ('copy', 'too-many', 'nmap-cap', 'lookup-failed', 'name-not-found', 'no-address', 'not-looked-up', 'name-blocked', 'not-checked', 'address-limit', 'test-build', 'this-computer', 'turned-off', 'favourite-script', 'favourite-list', 'favourite-browser', 'favourite-file', 'favourite-other', 'favourite-empty', 'favourite-unreadable', 'same-page', 'outside', 'redirect-no-answer', 'two-hops', 'redirect-not-looked-up', 'other-address', 'not-found-404', 'gone-410', 'into-home', 'not-http', 'data', 'empty', 'default-page', 'unfinished', 'status', 'redirect', 'redirect-odd')), -- a copy keeps its group's values, not its reason's
  http_code INTEGER CONSTRAINT "scan_file_entries.http_code: from 100 to 999" CHECK (http_code BETWEEN 100 AND 999), -- a code a server sent: 100 to 999 (typed up codes stop at 599)
  target TEXT CONSTRAINT "scan_file_entries.target: not empty" CHECK (length(target) > 0),
  fetch_failure TEXT CONSTRAINT "scan_file_entries.fetch_failure: one of too-long, closed, tls, other" CHECK (fetch_failure IN ('too-long', 'closed', 'tls', 'other')),
  no_answer TEXT CONSTRAINT "scan_file_entries.no_answer: one of bad-port, timeout, name-not-found, blocked, refused, unreachable, closed, closed-no-answer, plain-http, tls, other, name-outside" CHECK (no_answer IN ('bad-port', 'timeout', 'name-not-found', 'blocked', 'refused', 'unreachable', 'closed', 'closed-no-answer', 'plain-http', 'tls', 'other', 'name-outside')),
  name TEXT CONSTRAINT "scan_file_entries.name: not empty" CHECK (length(name) > 0),
  link TEXT CONSTRAINT "scan_file_entries.link: not empty" CHECK (length(link) > 0),
  no_site_name TEXT CONSTRAINT "scan_file_entries.no_site_name: not empty" CHECK (length(no_site_name) > 0),
  CONSTRAINT "scan_file_entries: a reason from its group's list, and none in a group without one" CHECK (CASE file_group WHEN 'not-read' THEN (reason IS 'copy' OR coalesce(reason IN ('too-many', 'nmap-cap'), 0)) WHEN 'lookup' THEN (reason IS 'copy' OR coalesce(reason IN ('lookup-failed', 'name-not-found', 'no-address', 'not-looked-up', 'name-blocked'), 0)) WHEN 'not-checked' THEN (reason IS 'copy' OR coalesce(reason IN ('not-checked', 'address-limit', 'test-build', 'this-computer', 'turned-off', 'favourite-script', 'favourite-list', 'favourite-browser', 'favourite-file', 'favourite-other', 'favourite-empty', 'favourite-unreadable'), 0)) WHEN 'same-page' THEN (reason IS 'copy' OR coalesce(reason IN ('same-page'), 0)) WHEN 'not-page' THEN (reason IS 'copy' OR coalesce(reason IN ('outside', 'redirect-no-answer', 'two-hops', 'redirect-not-looked-up', 'other-address', 'not-found-404', 'gone-410', 'into-home', 'test-build', 'not-http', 'data', 'empty', 'default-page', 'unfinished', 'status', 'redirect', 'redirect-odd'), 0)) ELSE (reason IS NULL OR reason IS 'copy') END),
  CONSTRAINT "scan_file_entries: http_code set exactly for an answer that isn't a page" CHECK ((reason IS 'status') = (http_code IS NOT NULL)),
  CONSTRAINT "scan_file_entries: target set exactly for a redirect or a favourite that isn't a website" CHECK ((coalesce(reason IN ('redirect', 'redirect-no-answer', 'redirect-not-looked-up', 'other-address', 'favourite-other'), 0)) = (target IS NOT NULL)),
  CONSTRAINT "scan_file_entries: fetch_failure set exactly for a page that stopped loading" CHECK ((reason IS 'unfinished') = (fetch_failure IS NOT NULL)),
  CONSTRAINT "scan_file_entries: no_answer set exactly for an address, or a redirect's page, that gave no answer" CHECK ((file_group = 'no-answer' OR reason IS 'redirect-no-answer') = (no_answer IS NOT NULL)),
  CONSTRAINT "scan_file_entries: name set exactly for an address behind your proxy" CHECK ((file_group = 'behind') = (name IS NOT NULL)),
  CONSTRAINT "scan_file_entries: link set exactly for an address that shares a result" CHECK ((reason IS 'same-page') = (link IS NOT NULL))
) STRICT;

CREATE TABLE scan_warnings (
  position INTEGER PRIMARY KEY CONSTRAINT "scan_warnings.position: at least 0" CHECK (position >= 0),
  kind TEXT NOT NULL CONSTRAINT "scan_warnings.kind: a kind HOPS's code names, starting with a lower-case letter" CHECK (kind GLOB '[a-z]*'),
  subject TEXT,
  count INTEGER CONSTRAINT "scan_warnings.count: at least 1" CHECK (count >= 1),
  total INTEGER CONSTRAINT "scan_warnings.total: at least 1" CHECK (total >= 1),
  detail TEXT,
  CONSTRAINT "scan_warnings: count no more than total" CHECK (count IS NULL OR total IS NULL OR count <= total)
) STRICT;

