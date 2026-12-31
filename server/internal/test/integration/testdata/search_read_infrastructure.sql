SELECT EXISTS (
           SELECT 1
             FROM information_schema.tables
            WHERE table_schema = 'audit'
              AND table_name = 'pending_events'
       ),
       EXISTS (
           SELECT 1
             FROM mysql.user
            WHERE user = 'tack_audit_operator'
       ),
       EXISTS (
           SELECT 1
             FROM information_schema.tables
            WHERE table_schema = 'audit'
              AND table_name = 'pending_events'
       )
