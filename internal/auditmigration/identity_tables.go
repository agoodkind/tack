package auditmigration

func accountHistoryTables() []copyTable {
	return []copyTable{
		newCopyTable(
			"public.users",
			"tack.users",
			[]copyColumn{
				{"id", uuidColumn},
			},
			[]copyColumn{
				{"email", textColumn},
				{"display_name", textColumn},
				{"avatar_url", textColumn},
				{"is_active", boolColumn},
				{columnCreatedAt, timeColumn},
				{columnUpdatedAt, timeColumn},
			},
		),
		newCopyTable(
			"public.api_tokens",
			"tack.api_tokens",
			[]copyColumn{
				{"id", uuidColumn},
			},
			[]copyColumn{
				{"user_id", uuidColumn},
				{"token_hash", tokenHashColumn},
				{"label", textColumn},
				{"last_used", timeColumn},
				{"expires_at", timeColumn},
				{columnCreatedAt, timeColumn},
			},
		),
		newCopyTable(
			"public.org_members",
			"tack.org_members",
			[]copyColumn{
				{"id", uuidColumn},
			},
			[]copyColumn{
				{columnOrganizationID, uuidColumn},
				{"user_id", uuidColumn},
				{"role", numberColumn},
				{columnCreatedAt, timeColumn},
			},
		),
	}
}
