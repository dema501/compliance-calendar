-- Remove seeded Study Alpha data in reverse foreign-key order.

DELETE FROM compliance.participants
WHERE participant_id IN (
    'A1000',
    'A1001',
    'A1002',
    'A1003',
    'A1004',
    'A1005',
    'A1006',
    'A1007',
    'A1008',
    'A1009',
    'A1010',
    'A1011',
    'A1012',
    'A1013'
);

DELETE FROM compliance.devices
WHERE device_id IN (
    'watch-x8.QX7M429TSLN',
    'watch-x8.QX7M42RJ2KR',
    'watch-x8.ZP3104KMVA',
    'watch-x8.ZP3105WQDE',
    'watch-x8.ZP3106HTBN',
    'watch-x8.ZP3108CLRU',
    'watch-x8.ZP3109YFOS',
    'watch-x8.ZP3110GXJT',
    'watch-x8.ZP3111NMAB',
    'watch-x8.ZP3112PQWL',
    'watch-x8.ZP3113VDEK',
    'watch-x8.ZP3114SRHC'
);

DELETE FROM compliance.sites
WHERE study_id = 'alpha'
  AND site_id IN (
    'Site 1',
    'Site 2',
    'Site 3'
);

DELETE FROM compliance.studies
WHERE study_id = 'alpha';
