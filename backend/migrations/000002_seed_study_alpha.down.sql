-- Remove seeded Study Alpha data in reverse foreign-key order.

DELETE FROM compliance.participants
WHERE id IN (
    '01a05a43-fc10-74f7-8666-12b72317a13b',
    '01a05a43-fc11-7133-9160-c799fd66b5eb',
    '01a05a43-fc12-7046-9e08-b3740daca0ee',
    '01a05a43-fc13-7672-bda1-0478f81e6a08',
    '01a05a43-fc14-796c-99f5-370a62982198',
    '01a05a43-fc15-7ca1-865e-3ec848904715',
    '01a05a43-fc16-7751-a64b-6a6da71db859',
    '01a05a43-fc17-7ae3-8a9a-9c311fa72be1',
    '01a05a43-fc18-7f8a-9b2c-24a43b936892',
    '01a05a43-fc19-7b6b-a136-00b6eea01746',
    '01a05a43-fc1a-77f9-8267-a002ef2619c7',
    '01a05a43-fc1b-7d49-9f2d-62b6aa1392bd',
    '01a05a43-fc1c-73c3-a989-70e9bf6e1655',
    '01a05a43-fc1d-7b3c-a183-d91d7fe6e1df'
);

DELETE FROM compliance.devices
WHERE id IN (
    '01a05a43-fc04-7130-a5dd-2bd90aad682c',
    '01a05a43-fc05-765b-a4cf-47a58068a0c3',
    '01a05a43-fc06-7c8d-9e3a-db8bc8ece7ba',
    '01a05a43-fc07-7022-9792-f3f3a074b739',
    '01a05a43-fc08-7650-92f3-866abb2b11b6',
    '01a05a43-fc09-78f7-acd5-081d02aa32f2',
    '01a05a43-fc0a-731a-9927-2802f0cc8c4c',
    '01a05a43-fc0b-7825-824e-5f03340094f5',
    '01a05a43-fc0c-7599-a77e-fddb81628c52',
    '01a05a43-fc0d-7257-b9fa-d5fb773205d1',
    '01a05a43-fc0e-7e3b-8b58-2028179fee02',
    '01a05a43-fc0f-756d-bbb9-800fbcdc8fe3'
);

DELETE FROM compliance.sites
WHERE id IN (
    '01a05a43-fc01-72d1-8505-901f6204d9e4',
    '01a05a43-fc02-7ba8-8385-6ad489f6165a',
    '01a05a43-fc03-7e99-9793-111f05e5b23c'
);

DELETE FROM compliance.studies
WHERE id = '01a05a43-fc00-77f1-b990-79fd6c2c1c88';
