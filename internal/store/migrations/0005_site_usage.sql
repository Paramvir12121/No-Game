-- Time spent on each website (the site only, never full links), for the
-- browser window in the foreground. It is part of that browser's app time.
CREATE TABLE site_usage (
    day     TEXT NOT NULL,
    site    TEXT NOT NULL,
    seconds INTEGER NOT NULL,
    PRIMARY KEY (day, site)
);
CREATE INDEX site_usage_site ON site_usage (site);
