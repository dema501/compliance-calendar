-- Remove seeded Study Alpha participants (cascades to compliance.daily_records).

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
