-- Each phone app's category (productive, distracting or neutral), the
-- same on the phone and the desktop: either can set it, and sync keeps the
-- later choice (at, Unix milliseconds). at = 0 is the phone's guess from
-- what Android says the app is, which any choice replaces.
CREATE TABLE phone_app_categories (
    app      TEXT PRIMARY KEY,
    category TEXT NOT NULL,
    at       INTEGER NOT NULL DEFAULT 0
);
