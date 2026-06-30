INSERT INTO prometheus_sources (name, url, auth_type, source_type, timezone, enabled)
VALUES (
    'prod-ap-south-1',
    'http://a48b467d652424e3388afb76db026397-1981154366.ap-south-1.elb.amazonaws.com:9090',
    'none',
    'single',
    '',
    TRUE
);
