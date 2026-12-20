package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_08_100000_create_workspaces_table", Run: createWorkspacesTable},
	{Name: "2026_12_08_100001_create_workspace_members_table", Run: createWorkspaceMembersTable},
	{Name: "2026_12_08_100002_create_categories_table", Run: createCategoriesTable},
	{Name: "2026_12_08_100003_create_products_table", Run: createProductsTable},
	{Name: "2026_12_08_100004_create_product_images_table", Run: createProductImagesTable},
	{Name: "2026_12_08_100005_create_packaging_tiers_table", Run: createPackagingTiersTable},
	{Name: "2026_12_08_100006_create_price_lists_table", Run: createPriceListsTable},
	{Name: "2026_12_08_100007_create_price_list_items_table", Run: createPriceListItemsTable},
	{Name: "2026_12_08_100008_create_catalog_links_table", Run: createCatalogLinksTable},
	{Name: "2026_12_08_100009_create_catalog_link_products_table", Run: createCatalogLinkProductsTable},
	{Name: "2026_12_08_100010_create_quote_requests_table", Run: createQuoteRequestsTable},
	{Name: "2026_12_08_100011_create_catalog_events_table", Run: createCatalogEventsTable},
	{Name: "2026_12_08_100012_create_catalog_imports_table", Run: createCatalogImportsTable},
	{Name: "2026_12_11_100000_verify_existing_users", Run: verifyExistingUsers},
	{Name: "2026_12_12_100000_add_onboarded_at_to_workspaces_table", Run: addOnboardedAtToWorkspacesTable},
	{Name: "2026_12_12_100102_add_catalog_events_dedup_index", Run: addCatalogEventsDedupIndex},
	{Name: "2026_12_12_100105_add_catalog_events_dashboard_index", Run: addCatalogEventsDashboardIndex},
	{Name: "2026_12_12_100106_add_catalog_events_analytics_indexes", Run: addCatalogEventsAnalyticsIndexes},
	{Name: "2026_12_12_100200_add_add_to_cart_to_catalog_events_table", Run: addAddToCartToCatalogEventsTable},
	{Name: "2026_12_13_100000_create_feedback_messages_table", Run: createFeedbackMessagesTable},
	{Name: "2026_12_18_100000_add_unique_label_to_packaging_tiers", Run: addUniqueLabelToPackagingTiers},
	{Name: "2026_12_18_100100_add_products_workspace_name_index", Run: addProductsWorkspaceNameIndex},
	{Name: "2026_12_20_100000_add_catalog_events_occurred_at_index", Run: addCatalogEventsOccurredAtIndex},
	{Name: "2026_12_20_100100_add_quote_requests_range_index", Run: addQuoteRequestsRangeIndex},
	{Name: "2026_12_20_100200_add_catalog_links_listing_indexes", Run: addCatalogLinksListingIndexes},
}
