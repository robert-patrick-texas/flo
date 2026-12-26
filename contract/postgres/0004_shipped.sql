-- What flo ships: the source that people and CSV files write to, the core groups, and the categories.
-- The slots follow the colors of the web interface. Slots 7 and 8 are free for an admin.

INSERT INTO source (kind, name) VALUES ('csv', 'CSV and edits in flo');

INSERT INTO traffic_group (name, slug, builtin, rest, list_order, note) VALUES
    ('Enterprise', 'enterprise', true, false, 1, 'Every address inside the enterprise'),
    ('Internet business', 'internet-business', true, false, 2, 'Cloud services, partners and other business traffic'),
    ('Internet other', 'internet-other', true, true, 3, 'Internet without Internet business'),
    ('Internet', 'internet', true, true, 4, 'Everything outside Enterprise');

UPDATE traffic_group SET includes = '{"enterprise": true}' WHERE slug = 'enterprise';
UPDATE traffic_group SET includes = '{"classes": ["extranet"]}' WHERE slug = 'internet-business';
UPDATE traffic_group g SET excludes = jsonb_build_object('groups', (SELECT jsonb_agg(o.id) FROM traffic_group o WHERE o.slug = 'enterprise'))
    WHERE slug = 'internet';
UPDATE traffic_group g SET excludes = jsonb_build_object('groups', (SELECT jsonb_agg(o.id ORDER BY o.id) FROM traffic_group o WHERE o.slug IN ('enterprise', 'internet-business')))
    WHERE slug = 'internet-other';

-- Rules that name a provider's list are added by the worker when that list is there for the first time.
INSERT INTO category (name, slug, slot, list_order) VALUES
    ('Voice and video', 'voice-and-video', 3, 10),
    ('Microsoft 365', 'microsoft-365', 1, 20),
    ('Software updates', 'software-updates', 2, 30),
    ('Backup', 'backup', 6, 40),
    ('File services', 'file-services', 5, 50),
    ('Web browsing', 'web-browsing', 4, 60),
    ('Databases', 'databases', 0, 70),
    ('Remote access', 'remote-access', 0, 80),
    ('Directory and names', 'directory-and-names', 0, 90),
    ('Mail', 'mail', 0, 100),
    ('Network control', 'network-control', 0, 110);

INSERT INTO rule (category_id, place, tests)
SELECT c.id, r.place, r.tests::jsonb FROM (VALUES
    ('voice-and-video', 1, '{"dscp": [46, 34, 24]}'),
    ('backup', 1, '{"protocols": [6], "ports": ["1556", "9392", "10000-10099", "13724", "13782"]}'),
    ('file-services', 1, '{"protocols": [6, 17], "ports": ["445", "139", "2049", "111"]}'),
    ('web-browsing', 1, '{"protocols": [6, 17], "ports": ["80", "443", "8080", "8443"]}'),
    ('databases', 1, '{"protocols": [6], "ports": ["1433", "1521", "3306", "5432", "27017"]}'),
    ('remote-access', 1, '{"protocols": [6, 17], "ports": ["22", "23", "3389", "5900-5903"]}'),
    ('directory-and-names', 1, '{"protocols": [6, 17], "ports": ["53", "88", "123", "135", "137-138", "389", "464", "636", "3268-3269"]}'),
    ('mail', 1, '{"protocols": [6], "ports": ["25", "110", "143", "465", "587", "993", "995"]}'),
    ('network-control', 1, '{"protocols": [17], "ports": ["161-162", "514", "1812-1813"]}'),
    ('network-control', 2, '{"protocols": [1, 2, 58, 88, 89, 103, 112]}'),
    ('network-control', 3, '{"protocols": [6], "ports": ["49", "179"]}')
) AS r (slug, place, tests) JOIN category c ON c.slug = r.slug;

UPDATE category c SET shipped = (SELECT jsonb_agg(r.tests ORDER BY r.place) FROM rule r WHERE r.category_id = c.id);
