SELECT COALESCE((SELECT SUM(index_length) FROM information_schema.tables WHERE table_schema = 'audit'), 0),
       COALESCE((SELECT SUM(data_length + index_length) FROM information_schema.tables WHERE table_schema = 'audit'), 0),
       COALESCE((SELECT SUM(data_length + index_length) FROM information_schema.tables WHERE table_schema = 'audit' AND table_name = 'events'), 0),
       (SELECT COUNT(*) FROM audit.events),
       COALESCE((SELECT SUM(data_length + index_length) FROM information_schema.tables WHERE table_schema = 'audit' AND table_name = 'event_parts'), 0),
       (SELECT COUNT(*) FROM audit.event_parts)
