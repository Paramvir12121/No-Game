-- Websites can be marked productive, neutral or distracting, like apps.
CREATE TABLE site_categories (
    site     TEXT PRIMARY KEY,
    category TEXT NOT NULL DEFAULT 'neutral'
             CHECK (category IN ('productive', 'neutral', 'distracting'))
);
