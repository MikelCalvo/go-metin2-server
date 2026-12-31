package migrations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	testManifestFilename                                     = "migrations.manifest.json"
	expectedBootstrapUpSHA256                                = "76ab086217590515cb9b1eb72d78f49abf766da977998c4c60b41825c8e92f78"
	expectedBootstrapDownSHA256                              = "140e8ba3c7a1c89cd942c13ef40160c74df5619093fe8c287c69cb978dba822d"
	expectedAccountCharacterRosterUpSHA256                   = "5385c65b2f00b6c64567d604176f99f84b39afae62d840939e49ab2994b053af"
	expectedAccountCharacterRosterDownSHA256                 = "cd8877ab1e88c4fe9a55d350bd5a89e1961ac88bd01423c5c1a1b0b8af37dc94"
	expectedCharacterItemStateUpSHA256                       = "122e94f3d39975a6d1cf7e2d9321177a408e195be484e5ea2ffd5a8fa61c9a24"
	expectedCharacterItemStateDownSHA256                     = "1a4dbc6d32c52a85eab837e00a9a63cc6c811b153a6054e5b568bdc3027592ee"
	expectedCharacterQuestStateUpSHA256                      = "d67b53bc4f6aeaf74e9721f760ab05279037293f4de9e7b0079813984de56862"
	expectedCharacterQuestStateDownSHA256                    = "70d2a9c4db6a47acd6574975c96449efd4eb6d3076db53c3eb6e21221936282f"
	expectedItemTemplateStateUpSHA256                        = "6b615d308f7a0b3a0c8a67ebd16661a3fe7d7c5e608ee397127398f4e6fa2e4c"
	expectedItemTemplateStateDownSHA256                      = "28d0adc265466bcfccaa683b7a777a3fbfb5aff146c962709532b0bb40bf3fce"
	expectedItemTemplateSafeboxRejectUpSHA256                = "83b5af7214706ffe8884d1ec841a190c2f6bf220b3899f11aa3850340643c280"
	expectedItemTemplateSafeboxRejectDownSHA256              = "7f04a66fc85f5e5b70be54c7ad8afae47d1b4e63004716e8814fdf141d3f1d81"
	expectedAuthLoginTicketHandoffUpSHA256                   = "e42ae108f6b12938f4f622cc6c71f1d091ad5fc51c9892df78c6f05f3207eae9"
	expectedAuthLoginTicketHandoffDownSHA256                 = "eec9767c316afeefe6319861e0a193df7b77c8e9eac6b42a2d6cf8f396127268"
	expectedStaticActorContentStateUpSHA256                  = "303d4608766de8147c676e4d93f27e53a3744bf09343b060ec662d9c2378d9ad"
	expectedStaticActorContentStateDownSHA256                = "8a58559911600f73c9f8c0e23bd4b4df8919a0c0dbe19c2ede6a2771ac43a2d7"
	expectedItemTemplateRefineInfoUpSHA256                   = "89ff5fd8c8e7f4c97a580b59d5b80196d5200aa0f19e1a3281691104e906788d"
	expectedItemTemplateRefineInfoDownSHA256                 = "446ab6e77951ed82c7ca5eadb41c27855cf7eb10ad7c807939e58f4f23450ec6"
	expectedBootstrapGroundItemStateUpSHA256                 = "7c7c3b9e20c680224777955be2d15dd86326d511208fa17e4048ec41beaf4abb"
	expectedBootstrapGroundItemStateDownSHA256               = "1509b9ae5105449c4ef1317b68d1ad8d05c120f2188b7c0fe110c84515381042"
	expectedCharacterPointStateUpSHA256                      = "2034ab84227eaa0701a257ed1dbd592d18e4d33fa09add30e05e93dcf4c8dc43"
	expectedCharacterPointStateDownSHA256                    = "a77745e16a6066f5acaa905699176b8e57ef809b4ae61383dd20fdd0fb8eeafa"
	expectedStaticActorPVEInteractionUpSHA256                = "97570fea21e09c8c744601d433ddf0bde0f302e61eb0a9d72c5c55a7d8f5bf60"
	expectedStaticActorPVEInteractionDownSHA256              = "ebd3d0e36da41f938604f63a42c45afa18a64ae1ceb32de645e2abb34d81819a"
	expectedStaticActorCombatProfileUpSHA256                 = "1ec2fff925f5d67303be45c770e52379a42339ee9d545ec80dd65ff0ddde319e"
	expectedStaticActorCombatProfileDownSHA256               = "6e704e0fa7b2dc5f7e27e8de33033f6c3210990133d6ba149055426cbecf276d"
	expectedCharacterSafeboxStateUpSHA256                    = "d800cec5d07278a6fa0b9d9004a0de3542e57c19b8565336fdbd865a6458caa4"
	expectedCharacterSafeboxStateDownSHA256                  = "f5cf1b200457d20c79feaa899098cb7a2718873ae64e4c229ab7581ab86e3ee1"
	expectedCharacterSafeboxMoneyUpSHA256                    = "b34a824a3633704b6292bc76ac031e0ef55ebe5bd95a8f13f5a495f42fdc83df"
	expectedCharacterSafeboxMoneyDownSHA256                  = "36cdb054ea3a6c1e3684187270f1a00700c7bed0ac01ee032ebcfb572f669efd"
	expectedStaticActorCombatProfileChaseDelayUpSHA256       = "46a250eb43cf8c028e8e3c3c51796b5a7a4ad0bc1a48c842eaf6b497dc500f26"
	expectedStaticActorCombatProfileChaseDelayDownSHA256     = "78ce07b720b72291e90450399e447eb36f5360028542a848af6571d53c8cc26f"
	expectedStaticActorCombatProfileReturnDelayUpSHA256      = "8bd010e58d13ddbe1648d3ba5856f9ab8928b7884d016700fb7c1319d98099e0"
	expectedStaticActorCombatProfileReturnDelayDownSHA256    = "c97dfb810f2ebfb6cbb22a5e427e2651dc62a59eb290df72551d7a1bc0186606"
	expectedStaticActorCombatProfileHomewardDelayUpSHA256    = "406280f0b2015794eedb71b996af0ea3c46fc7c175d90c5c0b2e35b5d318e7eb"
	expectedStaticActorCombatProfileHomewardDelayDownSHA256  = "1b940149c1cc637b4f242254c537eea07de79eb145d1143a5ba8dd7ef6f27585"
	expectedStaticActorCombatProfileMaxStepUpSHA256          = "3ca62a66d7e7fceadb6cc0026d789351e2964a5e3e12994440afe15368f70126"
	expectedStaticActorCombatProfileMaxStepDownSHA256        = "4df2bcd8f33129949bc4e55d23516b236a5d9f79b0e8eb85f22363c50d6186cb"
	expectedStaticActorCombatProfileReactionDelayUpSHA256    = "406145d66bdeaf91828ffde4dda055eee4cb646cd49e6d2f335e6828af902701"
	expectedStaticActorCombatProfileReactionDelayDownSHA256  = "fb73fac5fa47749811e1195bc28808af9ce2590e43839d7f33fc7e37d906d839"
	expectedItemTemplateRefineKeepOnFailUpSHA256             = "d30200655fde0196ed58133a10731313b3e78f95075bc96f10195f1543270ec0"
	expectedItemTemplateRefineKeepOnFailDownSHA256           = "3f9bc552194cde79abc99196670e7cf0c3b08578763a7ecca072e6e6f48068c8"
	expectedItemTemplateRefineFailResultVnumUpSHA256         = "49d20bbbe9c1e8649d4adcfb67e44486c227f252884461140b8c74cda013cc67"
	expectedItemTemplateRefineFailResultVnumDownSHA256       = "019f38278f7bb2c3f7190fec70e2da75d3bd3cf39f051c216c86a7a4a7f175a7"
	expectedCharacterMyShopUnitPricesUpSHA256                = "2601e7d972f4e65fb824680d291916cd6a91f5f0cea798211934c22f64ff632f"
	expectedCharacterMyShopUnitPricesDownSHA256              = "0ceec41ddafca4c178cbf94feed3fdd90e79ff17d1ca8bc967a90875ba7f4b77"
	expectedCharacterItemInstanceSocketsUpSHA256             = "77b20a6cf165b6a8ad3c4da9f57bfd62ad1138c9138f395212d35aa361863dd0"
	expectedCharacterItemInstanceSocketsDownSHA256           = "89a8b8e486b34afb5f76ea28da2af1bc5ed6b2f60820eb9757711398598205ec"
	expectedCharacterSafeboxItemInstanceSocketsUpSHA256      = "b8147582356c6adba99a3ddd7beb532494168026362b1309286f89da6f6f4394"
	expectedCharacterSafeboxItemInstanceSocketsDownSHA256    = "40660c2b6a9a9249bc518f779e1b568383327778b54019f9a4d959c1ac2ffc92"
	expectedBootstrapGroundItemInstanceSocketsUpSHA256       = "56a3c4641d50a9ff9ccfa093d9724be26578975a698e1394ec9d52c5614e3057"
	expectedBootstrapGroundItemInstanceSocketsDownSHA256     = "598b25a58b4c30c68dda8c8e0b3e895eadd3ec5ad25ce4dfdd9bb07104a1c278"
	expectedCharacterItemInstanceAttributesUpSHA256          = "79290176e5331cf33c968aafc7cafcb62323b24b882c9425237777b96d733085"
	expectedCharacterItemInstanceAttributesDownSHA256        = "0633bafd63ba08cd4d9842b3a2ec31b1660f6f87a80b0efd4cf90de555f21ced"
	expectedCharacterSafeboxItemInstanceAttributesUpSHA256   = "315aaf590009a3548a4bc4a2f46a0a9f76d70bf768ba8c6f2c7d43c4e8f1b36c"
	expectedCharacterSafeboxItemInstanceAttributesDownSHA256 = "973c16bc5768661898e12cba55b0c7a21aa0cf5e5ef905d6d79e65b004ba61d8"
	expectedBootstrapGroundItemInstanceAttributesUpSHA256    = "c7afca9b9e68e99926b644298df476dfb1bed88667246d0783d8b0a6f8c9df31"
	expectedBootstrapGroundItemInstanceAttributesDownSHA256  = "5785614d646db03278f59174ffef124b4f490e2bf59362794ae7dabf0411058c"
	expectedBootstrapGroundItemOwnershipTimerUpSHA256        = "d8e1b4a242e8b6270cedc7deba505ee67dbf755df9cc65402904cd1140283912"
	expectedBootstrapGroundItemOwnershipTimerDownSHA256      = "9ea446575a1f2d957eead206b09271babf630c681647714bb1b22924a849391f"
	expectedCubeRecipeStateUpSHA256                          = "cc7aec98ba728d7fe1dfd2d62b53b92cac9fe77fcad548a42ca42a04a1c65a4d"
	expectedCubeRecipeStateDownSHA256                        = "905f3a77440d946bdd9dcdca928ec146e06048c06cd1481ff30287dd50de6f66"
)

func TestBuiltInCatalogIsValid(t *testing.T) {
	catalog, err := Catalog()
	if err != nil {
		t.Fatalf("expected built-in migration catalog to validate: %v", err)
	}
	if len(catalog) == 0 {
		t.Fatal("expected at least one built-in migration")
	}

	first := catalog[0]
	if first.Version != 1 || first.Name != "bootstrap_schema_migrations" {
		t.Fatalf("unexpected first migration: %#v", first)
	}
	if first.UpPath != "0001_bootstrap_schema_migrations.up.sql" {
		t.Fatalf("unexpected first up path: %q", first.UpPath)
	}
	if first.DownPath != "0001_bootstrap_schema_migrations.down.sql" {
		t.Fatalf("unexpected first down path: %q", first.DownPath)
	}
	if first.UpSHA256 != expectedBootstrapUpSHA256 {
		t.Fatalf("unexpected first up checksum: got %q want %q", first.UpSHA256, expectedBootstrapUpSHA256)
	}
	if first.DownSHA256 != expectedBootstrapDownSHA256 {
		t.Fatalf("unexpected first down checksum: got %q want %q", first.DownSHA256, expectedBootstrapDownSHA256)
	}
	if !strings.Contains(strings.ToLower(first.UpSQL), "create table") || !strings.Contains(first.UpSQL, "schema_migrations") {
		t.Fatalf("expected first migration to create schema_migrations ledger, got:\n%s", first.UpSQL)
	}
	if !strings.Contains(first.UpSQL, "up_sha256") {
		t.Fatalf("expected schema_migrations ledger to pin applied up checksums, got:\n%s", first.UpSQL)
	}

	if len(catalog) < 2 {
		t.Fatalf("expected account/character roster migration after bootstrap ledger, got %d migrations", len(catalog))
	}
	second := catalog[1]
	if second.Version != 2 || second.Name != "account_character_roster" {
		t.Fatalf("unexpected second migration: %#v", second)
	}
	if second.UpPath != "0002_account_character_roster.up.sql" {
		t.Fatalf("unexpected second up path: %q", second.UpPath)
	}
	if second.DownPath != "0002_account_character_roster.down.sql" {
		t.Fatalf("unexpected second down path: %q", second.DownPath)
	}
	if second.UpSHA256 != expectedAccountCharacterRosterUpSHA256 {
		t.Fatalf("unexpected account/character roster up checksum: got %q want %q", second.UpSHA256, expectedAccountCharacterRosterUpSHA256)
	}
	if second.DownSHA256 != expectedAccountCharacterRosterDownSHA256 {
		t.Fatalf("unexpected account/character roster down checksum: got %q want %q", second.DownSHA256, expectedAccountCharacterRosterDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE accounts",
		"CREATE TABLE characters",
		"CREATE UNIQUE INDEX accounts_login_normalized_unique",
		"CREATE UNIQUE INDEX characters_account_slot_unique",
		"CREATE UNIQUE INDEX characters_name_normalized_unique",
		"FOREIGN KEY (account_id) REFERENCES accounts(id)",
		"CHECK (slot >= 0 AND slot < 4)",
	} {
		if !strings.Contains(second.UpSQL, want) {
			t.Fatalf("expected account/character roster migration to contain %q, got:\n%s", want, second.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE characters",
		"DROP TABLE accounts",
	} {
		if !strings.Contains(second.DownSQL, want) {
			t.Fatalf("expected account/character roster down migration to contain %q, got:\n%s", want, second.DownSQL)
		}
	}

	if len(catalog) < 3 {
		t.Fatalf("expected character item-state migration after account/character roster, got %d migrations", len(catalog))
	}
	third := catalog[2]
	if third.Version != 3 || third.Name != "character_item_state" {
		t.Fatalf("unexpected third migration: %#v", third)
	}
	if third.UpPath != "0003_character_item_state.up.sql" {
		t.Fatalf("unexpected third up path: %q", third.UpPath)
	}
	if third.DownPath != "0003_character_item_state.down.sql" {
		t.Fatalf("unexpected third down path: %q", third.DownPath)
	}
	if third.UpSHA256 != expectedCharacterItemStateUpSHA256 {
		t.Fatalf("unexpected character item-state up checksum: got %q want %q", third.UpSHA256, expectedCharacterItemStateUpSHA256)
	}
	if third.DownSHA256 != expectedCharacterItemStateDownSHA256 {
		t.Fatalf("unexpected character item-state down checksum: got %q want %q", third.DownSHA256, expectedCharacterItemStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE character_inventory_items",
		"CREATE TABLE character_equipment_items",
		"CREATE TABLE character_quickslots",
		"FOREIGN KEY (character_id) REFERENCES characters(id)",
		"CREATE UNIQUE INDEX character_inventory_items_character_slot_unique",
		"CREATE UNIQUE INDEX character_equipment_items_character_slot_unique",
		"CREATE UNIQUE INDEX character_quickslots_character_position_unique",
		"CHECK (slot >= 0 AND slot < 90)",
		"CHECK (position >= 0 AND position < 36)",
	} {
		if !strings.Contains(third.UpSQL, want) {
			t.Fatalf("expected character item-state migration to contain %q, got:\n%s", want, third.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE character_quickslots",
		"DROP TABLE character_equipment_items",
		"DROP TABLE character_inventory_items",
	} {
		if !strings.Contains(third.DownSQL, want) {
			t.Fatalf("expected character item-state down migration to contain %q, got:\n%s", want, third.DownSQL)
		}
	}

	if len(catalog) < 4 {
		t.Fatalf("expected character quest-state migration after item-state, got %d migrations", len(catalog))
	}
	fourth := catalog[3]
	if fourth.Version != 4 || fourth.Name != "character_quest_state" {
		t.Fatalf("unexpected fourth migration: %#v", fourth)
	}
	if fourth.UpPath != "0004_character_quest_state.up.sql" {
		t.Fatalf("unexpected fourth up path: %q", fourth.UpPath)
	}
	if fourth.DownPath != "0004_character_quest_state.down.sql" {
		t.Fatalf("unexpected fourth down path: %q", fourth.DownPath)
	}
	if fourth.UpSHA256 != expectedCharacterQuestStateUpSHA256 {
		t.Fatalf("unexpected character quest-state up checksum: got %q want %q", fourth.UpSHA256, expectedCharacterQuestStateUpSHA256)
	}
	if fourth.DownSHA256 != expectedCharacterQuestStateDownSHA256 {
		t.Fatalf("unexpected character quest-state down checksum: got %q want %q", fourth.DownSHA256, expectedCharacterQuestStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE character_quest_flags",
		"FOREIGN KEY (character_id) REFERENCES characters(id)",
		"PRIMARY KEY (character_id, quest_ref, flag_name)",
		"CREATE INDEX character_quest_flags_quest_ref_index",
		"CHECK (character_id > 0)",
		"CHECK (value > 0)",
	} {
		if !strings.Contains(fourth.UpSQL, want) {
			t.Fatalf("expected character quest-state migration to contain %q, got:\n%s", want, fourth.UpSQL)
		}
	}
	if !strings.Contains(fourth.DownSQL, "DROP TABLE character_quest_flags") {
		t.Fatalf("expected character quest-state down migration to drop quest flags, got:\n%s", fourth.DownSQL)
	}

	if len(catalog) < 6 {
		t.Fatalf("expected item-template-state and safebox-reject migrations after quest-state, got %d migrations", len(catalog))
	}
	fifth := catalog[4]
	if fifth.Version != 5 || fifth.Name != "item_template_state" {
		t.Fatalf("unexpected fifth migration: %#v", fifth)
	}
	if fifth.UpPath != "0005_item_template_state.up.sql" {
		t.Fatalf("unexpected fifth up path: %q", fifth.UpPath)
	}
	if fifth.DownPath != "0005_item_template_state.down.sql" {
		t.Fatalf("unexpected fifth down path: %q", fifth.DownPath)
	}
	if fifth.UpSHA256 != expectedItemTemplateStateUpSHA256 {
		t.Fatalf("unexpected item-template-state up checksum: got %q want %q", fifth.UpSHA256, expectedItemTemplateStateUpSHA256)
	}
	if fifth.DownSHA256 != expectedItemTemplateStateDownSHA256 {
		t.Fatalf("unexpected item-template-state down checksum: got %q want %q", fifth.DownSHA256, expectedItemTemplateStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE item_templates",
		"CREATE TABLE item_template_sockets",
		"CREATE TABLE item_template_attributes",
		"CREATE TABLE item_template_use_effects",
		"CREATE TABLE item_template_equip_effects",
		"PRIMARY KEY (vnum, position)",
		"FOREIGN KEY (vnum) REFERENCES item_templates(vnum)",
		"CHECK (max_count > 0 AND max_count <= 255)",
		"CHECK (shop_buy_price >= 0 AND shop_buy_price <= 4294967295)",
		"CHECK (equip_slot IN ('', 'body', 'weapon', 'head', 'hair', 'shield', 'wrist', 'shoes', 'neck', 'ear', 'unique1', 'unique2', 'arrow'))",
	} {
		if !strings.Contains(fifth.UpSQL, want) {
			t.Fatalf("expected item-template-state migration to contain %q, got:\n%s", want, fifth.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE item_template_equip_effects",
		"DROP TABLE item_template_use_effects",
		"DROP TABLE item_template_attributes",
		"DROP TABLE item_template_sockets",
		"DROP TABLE item_templates",
	} {
		if !strings.Contains(fifth.DownSQL, want) {
			t.Fatalf("expected item-template-state down migration to contain %q, got:\n%s", want, fifth.DownSQL)
		}
	}

	sixth := catalog[5]
	if sixth.Version != 6 || sixth.Name != "item_template_safebox_reject_message" {
		t.Fatalf("unexpected sixth migration: %#v", sixth)
	}
	if sixth.UpPath != "0006_item_template_safebox_reject_message.up.sql" {
		t.Fatalf("unexpected sixth up path: %q", sixth.UpPath)
	}
	if sixth.DownPath != "0006_item_template_safebox_reject_message.down.sql" {
		t.Fatalf("unexpected sixth down path: %q", sixth.DownPath)
	}
	if sixth.UpSHA256 != expectedItemTemplateSafeboxRejectUpSHA256 {
		t.Fatalf("unexpected item-template-safebox-reject up checksum: got %q want %q", sixth.UpSHA256, expectedItemTemplateSafeboxRejectUpSHA256)
	}
	if sixth.DownSHA256 != expectedItemTemplateSafeboxRejectDownSHA256 {
		t.Fatalf("unexpected item-template-safebox-reject down checksum: got %q want %q", sixth.DownSHA256, expectedItemTemplateSafeboxRejectDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE item_templates ADD COLUMN safebox_reject_message",
		"CHECK (safebox_reject_message = '' OR anti_safebox = 1)",
	} {
		if !strings.Contains(sixth.UpSQL, want) {
			t.Fatalf("expected item-template-safebox-reject migration to contain %q, got:\n%s", want, sixth.UpSQL)
		}
	}
	if !strings.Contains(sixth.DownSQL, "ALTER TABLE item_templates DROP COLUMN safebox_reject_message") {
		t.Fatalf("expected item-template-safebox-reject down migration to drop column, got:\n%s", sixth.DownSQL)
	}

	if len(catalog) < 7 {
		t.Fatalf("expected auth login-ticket handoff migration after item-template safebox reject, got %d", len(catalog))
	}
	seventh := catalog[6]
	if seventh.Version != 7 || seventh.Name != "auth_login_ticket_handoff" {
		t.Fatalf("unexpected seventh migration: %#v", seventh)
	}
	if seventh.UpPath != "0007_auth_login_ticket_handoff.up.sql" {
		t.Fatalf("unexpected seventh up path: %q", seventh.UpPath)
	}
	if seventh.DownPath != "0007_auth_login_ticket_handoff.down.sql" {
		t.Fatalf("unexpected seventh down path: %q", seventh.DownPath)
	}
	if seventh.UpSHA256 != expectedAuthLoginTicketHandoffUpSHA256 {
		t.Fatalf("unexpected auth-login-ticket-handoff up checksum: got %q want %q", seventh.UpSHA256, expectedAuthLoginTicketHandoffUpSHA256)
	}
	if seventh.DownSHA256 != expectedAuthLoginTicketHandoffDownSHA256 {
		t.Fatalf("unexpected auth-login-ticket-handoff down checksum: got %q want %q", seventh.DownSHA256, expectedAuthLoginTicketHandoffDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE auth_login_tickets",
		"login_key BIGINT NOT NULL",
		"issued_at TEXT NOT NULL",
		"consumed_at TEXT",
		"characters_snapshot_json TEXT NOT NULL",
		"CHECK (login_key > 0 AND login_key <= 4294967295)",
		"CHECK (consumed_at IS NULL OR consumed_at >= issued_at)",
		"CHECK (characters_snapshot_json <> '')",
		"CREATE UNIQUE INDEX auth_login_tickets_active_login_key_unique",
		"WHERE consumed_at IS NULL",
	} {
		if !strings.Contains(seventh.UpSQL, want) {
			t.Fatalf("expected auth-login-ticket-handoff migration to contain %q, got:\n%s", want, seventh.UpSQL)
		}
	}
	if !strings.Contains(seventh.DownSQL, "DROP TABLE auth_login_tickets") {
		t.Fatalf("expected auth-login-ticket-handoff down migration to drop ticket table, got:\n%s", seventh.DownSQL)
	}

	if len(catalog) < 8 {
		t.Fatalf("expected static actor content-state migration after auth login-ticket handoff, got %d", len(catalog))
	}
	eighth := catalog[7]
	if eighth.Version != 8 || eighth.Name != "static_actor_content_state" {
		t.Fatalf("unexpected eighth migration: %#v", eighth)
	}
	if eighth.UpPath != "0008_static_actor_content_state.up.sql" {
		t.Fatalf("unexpected eighth up path: %q", eighth.UpPath)
	}
	if eighth.DownPath != "0008_static_actor_content_state.down.sql" {
		t.Fatalf("unexpected eighth down path: %q", eighth.DownPath)
	}
	if eighth.UpSHA256 != expectedStaticActorContentStateUpSHA256 {
		t.Fatalf("unexpected static-actor-content-state up checksum: got %q want %q", eighth.UpSHA256, expectedStaticActorContentStateUpSHA256)
	}
	if eighth.DownSHA256 != expectedStaticActorContentStateDownSHA256 {
		t.Fatalf("unexpected static-actor-content-state down checksum: got %q want %q", eighth.DownSHA256, expectedStaticActorContentStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE static_actors",
		"CREATE TABLE static_actor_reward_drops",
		"CREATE TABLE interaction_definitions",
		"CREATE TABLE interaction_merchant_catalog_entries",
		"FOREIGN KEY (entity_id) REFERENCES static_actors(entity_id)",
		"CHECK (race_num > 0 AND race_num <= 65535)",
		"CHECK (kind IN ('info', 'talk', 'warp', 'shop_preview'))",
		"CHECK (price > 0 AND price <= 4294967295)",
		"CREATE UNIQUE INDEX static_actors_spawn_group_ref_unique",
	} {
		if !strings.Contains(eighth.UpSQL, want) {
			t.Fatalf("expected static-actor-content-state migration to contain %q, got:\n%s", want, eighth.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE interaction_merchant_catalog_entries",
		"DROP TABLE interaction_definitions",
		"DROP TABLE static_actor_reward_drops",
		"DROP TABLE static_actors",
	} {
		if !strings.Contains(eighth.DownSQL, want) {
			t.Fatalf("expected static-actor-content-state down migration to contain %q, got:\n%s", want, eighth.DownSQL)
		}
	}

	if len(catalog) < 9 {
		t.Fatalf("expected item-template refine-info migration after static actor content-state, got %d", len(catalog))
	}
	ninth := catalog[8]
	if ninth.Version != 9 || ninth.Name != "item_template_refine_info" {
		t.Fatalf("unexpected ninth migration: %#v", ninth)
	}
	if ninth.UpPath != "0009_item_template_refine_info.up.sql" {
		t.Fatalf("unexpected ninth up path: %q", ninth.UpPath)
	}
	if ninth.DownPath != "0009_item_template_refine_info.down.sql" {
		t.Fatalf("unexpected ninth down path: %q", ninth.DownPath)
	}
	if ninth.UpSHA256 != expectedItemTemplateRefineInfoUpSHA256 {
		t.Fatalf("unexpected item-template-refine-info up checksum: got %q want %q", ninth.UpSHA256, expectedItemTemplateRefineInfoUpSHA256)
	}
	if ninth.DownSHA256 != expectedItemTemplateRefineInfoDownSHA256 {
		t.Fatalf("unexpected item-template-refine-info down checksum: got %q want %q", ninth.DownSHA256, expectedItemTemplateRefineInfoDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE item_template_refine_infos",
		"CREATE TABLE item_template_refine_materials",
		"FOREIGN KEY (vnum) REFERENCES item_templates(vnum)",
		"FOREIGN KEY (vnum) REFERENCES item_template_refine_infos(vnum)",
		"CHECK (result_vnum > 0 AND result_vnum <= 4294967295)",
		"CHECK (cost >= 0 AND cost <= 2147483647)",
		"CHECK (probability >= 0 AND probability <= 100)",
		"CHECK (position >= 0 AND position < 5)",
		"CHECK (count > 0 AND count <= 2147483647)",
	} {
		if !strings.Contains(ninth.UpSQL, want) {
			t.Fatalf("expected item-template-refine-info migration to contain %q, got:\n%s", want, ninth.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE item_template_refine_materials",
		"DROP TABLE item_template_refine_infos",
	} {
		if !strings.Contains(ninth.DownSQL, want) {
			t.Fatalf("expected item-template-refine-info down migration to contain %q, got:\n%s", want, ninth.DownSQL)
		}
	}

	if len(catalog) < 10 {
		t.Fatalf("expected bootstrap ground-item state migration after item-template refine-info, got %d", len(catalog))
	}
	tenth := catalog[9]
	if tenth.Version != 10 || tenth.Name != "bootstrap_ground_item_state" {
		t.Fatalf("unexpected tenth migration: %#v", tenth)
	}
	if tenth.UpPath != "0010_bootstrap_ground_item_state.up.sql" {
		t.Fatalf("unexpected tenth up path: %q", tenth.UpPath)
	}
	if tenth.DownPath != "0010_bootstrap_ground_item_state.down.sql" {
		t.Fatalf("unexpected tenth down path: %q", tenth.DownPath)
	}
	if tenth.UpSHA256 != expectedBootstrapGroundItemStateUpSHA256 {
		t.Fatalf("unexpected bootstrap-ground-item-state up checksum: got %q want %q", tenth.UpSHA256, expectedBootstrapGroundItemStateUpSHA256)
	}
	if tenth.DownSHA256 != expectedBootstrapGroundItemStateDownSHA256 {
		t.Fatalf("unexpected bootstrap-ground-item-state down checksum: got %q want %q", tenth.DownSHA256, expectedBootstrapGroundItemStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE bootstrap_ground_items",
		"vid BIGINT PRIMARY KEY",
		"owner_login TEXT NOT NULL",
		"owner_character_id BIGINT NOT NULL",
		"owner_vid BIGINT NOT NULL",
		"owner_name TEXT NOT NULL",
		"gold_amount BIGINT",
		"item_count INTEGER",
		"pickup_range INTEGER NOT NULL DEFAULT 300",
		"FOREIGN KEY (owner_character_id) REFERENCES characters(id)",
		"CHECK (vid > 0 AND vid <= 4294967295)",
		"CHECK (map_index > 0)",
		"CHECK (owner_name <> '' AND length(owner_name) <= 25)",
		"item_count IS NOT NULL AND item_count > 0 AND item_count <= 255 AND gold_amount IS NULL",
		"item_count IS NULL AND gold_amount IS NOT NULL AND gold_amount > 0 AND gold_amount <= 2147483647 AND vnum = 1",
		"CREATE INDEX bootstrap_ground_items_map_index_index",
		"CREATE INDEX bootstrap_ground_items_owner_identity_index",
	} {
		if !strings.Contains(tenth.UpSQL, want) {
			t.Fatalf("expected bootstrap-ground-item-state migration to contain %q, got:\n%s", want, tenth.UpSQL)
		}
	}
	if !strings.Contains(tenth.DownSQL, "DROP TABLE bootstrap_ground_items") {
		t.Fatalf("expected bootstrap-ground-item-state down migration to drop ground items, got:\n%s", tenth.DownSQL)
	}

	if len(catalog) < 11 {
		t.Fatalf("expected character point-state migration after bootstrap ground-item state, got %d", len(catalog))
	}
	eleventh := catalog[10]
	if eleventh.Version != 11 || eleventh.Name != "character_point_state" {
		t.Fatalf("unexpected eleventh migration: %#v", eleventh)
	}
	if eleventh.UpPath != "0011_character_point_state.up.sql" {
		t.Fatalf("unexpected eleventh up path: %q", eleventh.UpPath)
	}
	if eleventh.DownPath != "0011_character_point_state.down.sql" {
		t.Fatalf("unexpected eleventh down path: %q", eleventh.DownPath)
	}
	if eleventh.UpSHA256 != expectedCharacterPointStateUpSHA256 {
		t.Fatalf("unexpected character-point-state up checksum: got %q want %q", eleventh.UpSHA256, expectedCharacterPointStateUpSHA256)
	}
	if eleventh.DownSHA256 != expectedCharacterPointStateDownSHA256 {
		t.Fatalf("unexpected character-point-state down checksum: got %q want %q", eleventh.DownSHA256, expectedCharacterPointStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE character_points",
		"character_id BIGINT NOT NULL",
		"point_index INTEGER NOT NULL",
		"value BIGINT NOT NULL",
		"PRIMARY KEY (character_id, point_index)",
		"FOREIGN KEY (character_id) REFERENCES characters(id)",
		"CHECK (character_id > 0)",
		"CHECK (point_index >= 0 AND point_index < 255)",
		"CHECK (value >= -2147483648 AND value <= 2147483647)",
		"CREATE INDEX character_points_character_index",
	} {
		if !strings.Contains(eleventh.UpSQL, want) {
			t.Fatalf("expected character-point-state migration to contain %q, got:\n%s", want, eleventh.UpSQL)
		}
	}
	if !strings.Contains(eleventh.DownSQL, "DROP TABLE character_points") {
		t.Fatalf("expected character-point-state down migration to drop points, got:\n%s", eleventh.DownSQL)
	}

	if len(catalog) < 12 {
		t.Fatalf("expected static-actor PvE interaction-state migration after character point-state, got %d", len(catalog))
	}
	twelfth := catalog[11]
	if twelfth.Version != 12 || twelfth.Name != "static_actor_pve_interaction_state" {
		t.Fatalf("unexpected twelfth migration: %#v", twelfth)
	}
	if twelfth.UpPath != "0012_static_actor_pve_interaction_state.up.sql" {
		t.Fatalf("unexpected twelfth up path: %q", twelfth.UpPath)
	}
	if twelfth.DownPath != "0012_static_actor_pve_interaction_state.down.sql" {
		t.Fatalf("unexpected twelfth down path: %q", twelfth.DownPath)
	}
	if twelfth.UpSHA256 != expectedStaticActorPVEInteractionUpSHA256 {
		t.Fatalf("unexpected static-actor-pve-interaction-state up checksum: got %q want %q", twelfth.UpSHA256, expectedStaticActorPVEInteractionUpSHA256)
	}
	if twelfth.DownSHA256 != expectedStaticActorPVEInteractionDownSHA256 {
		t.Fatalf("unexpected static-actor-pve-interaction-state down checksum: got %q want %q", twelfth.DownSHA256, expectedStaticActorPVEInteractionDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE interaction_definitions_mig12",
		"CREATE TABLE interaction_quest_flag_reward_items",
		"CREATE TABLE interaction_quest_flag_consume_items",
		"CHECK (kind IN ('info', 'talk', 'warp', 'shop_preview', 'open_safebox', 'quest_flag'))",
		"reward_quest_ref TEXT NOT NULL DEFAULT ''",
		"require_quest_flag TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE interaction_definitions_mig12 RENAME TO interaction_definitions",
		"DROP TABLE interaction_quest_flag_consume_items",
	} {
		if !strings.Contains(twelfth.UpSQL, want) && !strings.Contains(twelfth.DownSQL, want) {
			t.Fatalf("expected static-actor-pve-interaction-state migration to contain %q, got up:\n%s\ndown:\n%s", want, twelfth.UpSQL, twelfth.DownSQL)
		}
	}
	for _, want := range []string{
		"CREATE TABLE interaction_quest_flag_reward_items",
		"CREATE TABLE interaction_quest_flag_consume_items",
		"CHECK (kind IN ('info', 'talk', 'warp', 'shop_preview', 'open_safebox', 'quest_flag'))",
		"reward_quest_ref TEXT NOT NULL DEFAULT ''",
	} {
		if !strings.Contains(twelfth.UpSQL, want) {
			t.Fatalf("expected static-actor-pve-interaction-state up migration to contain %q, got:\n%s", want, twelfth.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE interaction_quest_flag_consume_items",
		"DROP TABLE interaction_quest_flag_reward_items",
		"CHECK (kind IN ('info', 'talk', 'warp', 'shop_preview'))",
	} {
		if !strings.Contains(twelfth.DownSQL, want) {
			t.Fatalf("expected static-actor-pve-interaction-state down migration to contain %q, got:\n%s", want, twelfth.DownSQL)
		}
	}

	if len(catalog) < 13 {
		t.Fatalf("expected static-actor combat-profile-state migration after PvE interaction-state, got %d", len(catalog))
	}
	thirteenth := catalog[12]
	if thirteenth.Version != 13 || thirteenth.Name != "static_actor_combat_profile_state" {
		t.Fatalf("unexpected thirteenth migration: %#v", thirteenth)
	}
	if thirteenth.UpPath != "0013_static_actor_combat_profile_state.up.sql" {
		t.Fatalf("unexpected thirteenth up path: %q", thirteenth.UpPath)
	}
	if thirteenth.DownPath != "0013_static_actor_combat_profile_state.down.sql" {
		t.Fatalf("unexpected thirteenth down path: %q", thirteenth.DownPath)
	}
	if thirteenth.UpSHA256 != expectedStaticActorCombatProfileUpSHA256 {
		t.Fatalf("unexpected static-actor-combat-profile-state up checksum: got %q want %q", thirteenth.UpSHA256, expectedStaticActorCombatProfileUpSHA256)
	}
	if thirteenth.DownSHA256 != expectedStaticActorCombatProfileDownSHA256 {
		t.Fatalf("unexpected static-actor-combat-profile-state down checksum: got %q want %q", thirteenth.DownSHA256, expectedStaticActorCombatProfileDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE static_actor_combat_profiles",
		"CREATE TABLE static_actor_combat_profile_death_reward_drops",
		"CHECK (profile NOT IN ('practice_mob', 'training_dummy'))",
		"CHECK (retaliation_point_delta <= 0)",
		"CREATE UNIQUE INDEX static_actor_combat_profile_death_reward_drops_profile_item_vnum_index",
		"DROP TABLE IF EXISTS static_actor_combat_profiles",
	} {
		if !strings.Contains(thirteenth.UpSQL, want) && !strings.Contains(thirteenth.DownSQL, want) {
			t.Fatalf("expected static-actor-combat-profile-state migration to contain %q, got up:\n%s\ndown:\n%s", want, thirteenth.UpSQL, thirteenth.DownSQL)
		}
	}
	for _, want := range []string{
		"CREATE TABLE static_actor_combat_profiles",
		"CREATE TABLE static_actor_combat_profile_death_reward_drops",
		"CHECK (profile NOT IN ('practice_mob', 'training_dummy'))",
	} {
		if !strings.Contains(thirteenth.UpSQL, want) {
			t.Fatalf("expected static-actor-combat-profile-state up migration to contain %q, got:\n%s", want, thirteenth.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE IF EXISTS static_actor_combat_profile_death_reward_drops",
		"DROP TABLE IF EXISTS static_actor_combat_profiles",
	} {
		if !strings.Contains(thirteenth.DownSQL, want) {
			t.Fatalf("expected static-actor-combat-profile-state down migration to contain %q, got:\n%s", want, thirteenth.DownSQL)
		}
	}

	if len(catalog) < 14 {
		t.Fatalf("expected character safebox-state migration after combat-profile-state, got %d", len(catalog))
	}
	fourteenth := catalog[13]
	if fourteenth.Version != 14 || fourteenth.Name != "character_safebox_state" {
		t.Fatalf("unexpected fourteenth migration: %#v", fourteenth)
	}
	if fourteenth.UpPath != "0014_character_safebox_state.up.sql" {
		t.Fatalf("unexpected fourteenth up path: %q", fourteenth.UpPath)
	}
	if fourteenth.DownPath != "0014_character_safebox_state.down.sql" {
		t.Fatalf("unexpected fourteenth down path: %q", fourteenth.DownPath)
	}
	if fourteenth.UpSHA256 != expectedCharacterSafeboxStateUpSHA256 {
		t.Fatalf("unexpected character-safebox-state up checksum: got %q want %q", fourteenth.UpSHA256, expectedCharacterSafeboxStateUpSHA256)
	}
	if fourteenth.DownSHA256 != expectedCharacterSafeboxStateDownSHA256 {
		t.Fatalf("unexpected character-safebox-state down checksum: got %q want %q", fourteenth.DownSHA256, expectedCharacterSafeboxStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE character_safebox_passwords",
		"CREATE TABLE character_safebox_items",
		"CHECK (cell >= 0 AND cell < 15)",
		"CHECK (length(password) <= 6)",
		"CREATE UNIQUE INDEX character_safebox_items_character_cell_unique",
	} {
		if !strings.Contains(fourteenth.UpSQL, want) {
			t.Fatalf("expected character-safebox-state up migration to contain %q, got:\n%s", want, fourteenth.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE IF EXISTS character_safebox_items",
		"DROP TABLE IF EXISTS character_safebox_passwords",
	} {
		if !strings.Contains(fourteenth.DownSQL, want) {
			t.Fatalf("expected character-safebox-state down migration to contain %q, got:\n%s", want, fourteenth.DownSQL)
		}
	}

	if len(catalog) < 15 {
		t.Fatalf("expected character safebox-money migration after safebox-state, got %d", len(catalog))
	}
	fifteenth := catalog[14]
	if fifteenth.Version != 15 || fifteenth.Name != "character_safebox_money" {
		t.Fatalf("unexpected fifteenth migration: %#v", fifteenth)
	}
	if fifteenth.UpPath != "0015_character_safebox_money.up.sql" {
		t.Fatalf("unexpected fifteenth up path: %q", fifteenth.UpPath)
	}
	if fifteenth.DownPath != "0015_character_safebox_money.down.sql" {
		t.Fatalf("unexpected fifteenth down path: %q", fifteenth.DownPath)
	}
	if fifteenth.UpSHA256 != expectedCharacterSafeboxMoneyUpSHA256 {
		t.Fatalf("unexpected character-safebox-money up checksum: got %q want %q", fifteenth.UpSHA256, expectedCharacterSafeboxMoneyUpSHA256)
	}
	if fifteenth.DownSHA256 != expectedCharacterSafeboxMoneyDownSHA256 {
		t.Fatalf("unexpected character-safebox-money down checksum: got %q want %q", fifteenth.DownSHA256, expectedCharacterSafeboxMoneyDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE character_safebox_passwords",
		"ADD COLUMN money INTEGER NOT NULL DEFAULT 0",
		"CHECK (money >= 0 AND money <= 2147483647)",
	} {
		if !strings.Contains(fifteenth.UpSQL, want) {
			t.Fatalf("expected character-safebox-money up migration to contain %q, got:\n%s", want, fifteenth.UpSQL)
		}
	}
	if !strings.Contains(fifteenth.DownSQL, "ALTER TABLE character_safebox_passwords DROP COLUMN money") {
		t.Fatalf("expected character-safebox-money down migration to drop money, got:\n%s", fifteenth.DownSQL)
	}

	if len(catalog) < 16 {
		t.Fatalf("expected combat-profile chase-delay migration after safebox-money, got %d", len(catalog))
	}
	sixteenth := catalog[15]
	if sixteenth.Version != 16 || sixteenth.Name != "static_actor_combat_profile_chase_delay" {
		t.Fatalf("unexpected sixteenth migration: %#v", sixteenth)
	}
	if sixteenth.UpPath != "0016_static_actor_combat_profile_chase_delay.up.sql" {
		t.Fatalf("unexpected sixteenth up path: %q", sixteenth.UpPath)
	}
	if sixteenth.DownPath != "0016_static_actor_combat_profile_chase_delay.down.sql" {
		t.Fatalf("unexpected sixteenth down path: %q", sixteenth.DownPath)
	}
	if sixteenth.UpSHA256 != expectedStaticActorCombatProfileChaseDelayUpSHA256 {
		t.Fatalf("unexpected combat-profile chase-delay up checksum: got %q want %q", sixteenth.UpSHA256, expectedStaticActorCombatProfileChaseDelayUpSHA256)
	}
	if sixteenth.DownSHA256 != expectedStaticActorCombatProfileChaseDelayDownSHA256 {
		t.Fatalf("unexpected combat-profile chase-delay down checksum: got %q want %q", sixteenth.DownSHA256, expectedStaticActorCombatProfileChaseDelayDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE static_actor_combat_profiles",
		"ADD COLUMN chase_delay_ms BIGINT NOT NULL DEFAULT 0",
		"CHECK (chase_delay_ms = 0 OR (chase_delay_ms > 1000 AND chase_delay_ms <= 60000))",
	} {
		if !strings.Contains(sixteenth.UpSQL, want) {
			t.Fatalf("expected combat-profile chase-delay up migration to contain %q, got:\n%s", want, sixteenth.UpSQL)
		}
	}
	if !strings.Contains(sixteenth.DownSQL, "ALTER TABLE static_actor_combat_profiles DROP COLUMN chase_delay_ms") {
		t.Fatalf("expected combat-profile chase-delay down migration to drop chase_delay_ms, got:\n%s", sixteenth.DownSQL)
	}

	if len(catalog) < 17 {
		t.Fatalf("expected combat-profile return-delay migration after chase-delay, got %d", len(catalog))
	}
	seventeenth := catalog[16]
	if seventeenth.Version != 17 || seventeenth.Name != "static_actor_combat_profile_return_delay" {
		t.Fatalf("unexpected seventeenth migration: %#v", seventeenth)
	}
	if seventeenth.UpPath != "0017_static_actor_combat_profile_return_delay.up.sql" {
		t.Fatalf("unexpected seventeenth up path: %q", seventeenth.UpPath)
	}
	if seventeenth.DownPath != "0017_static_actor_combat_profile_return_delay.down.sql" {
		t.Fatalf("unexpected seventeenth down path: %q", seventeenth.DownPath)
	}
	if seventeenth.UpSHA256 != expectedStaticActorCombatProfileReturnDelayUpSHA256 {
		t.Fatalf("unexpected combat-profile return-delay up checksum: got %q want %q", seventeenth.UpSHA256, expectedStaticActorCombatProfileReturnDelayUpSHA256)
	}
	if seventeenth.DownSHA256 != expectedStaticActorCombatProfileReturnDelayDownSHA256 {
		t.Fatalf("unexpected combat-profile return-delay down checksum: got %q want %q", seventeenth.DownSHA256, expectedStaticActorCombatProfileReturnDelayDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE static_actor_combat_profiles",
		"ADD COLUMN return_delay_ms BIGINT NOT NULL DEFAULT 0",
		"CHECK (return_delay_ms = 0 OR (return_delay_ms >= 250 AND return_delay_ms <= 60000))",
	} {
		if !strings.Contains(seventeenth.UpSQL, want) {
			t.Fatalf("expected combat-profile return-delay up migration to contain %q, got:\n%s", want, seventeenth.UpSQL)
		}
	}
	if !strings.Contains(seventeenth.DownSQL, "ALTER TABLE static_actor_combat_profiles DROP COLUMN return_delay_ms") {
		t.Fatalf("expected combat-profile return-delay down migration to drop return_delay_ms, got:\n%s", seventeenth.DownSQL)
	}

	if len(catalog) < 18 {
		t.Fatalf("expected combat-profile homeward-delay migration after return-delay, got %d", len(catalog))
	}
	eighteenth := catalog[17]
	if eighteenth.Version != 18 || eighteenth.Name != "static_actor_combat_profile_homeward_delay" {
		t.Fatalf("unexpected eighteenth migration: %#v", eighteenth)
	}
	if eighteenth.UpPath != "0018_static_actor_combat_profile_homeward_delay.up.sql" {
		t.Fatalf("unexpected eighteenth up path: %q", eighteenth.UpPath)
	}
	if eighteenth.DownPath != "0018_static_actor_combat_profile_homeward_delay.down.sql" {
		t.Fatalf("unexpected eighteenth down path: %q", eighteenth.DownPath)
	}
	if eighteenth.UpSHA256 != expectedStaticActorCombatProfileHomewardDelayUpSHA256 {
		t.Fatalf("unexpected combat-profile homeward-delay up checksum: got %q want %q", eighteenth.UpSHA256, expectedStaticActorCombatProfileHomewardDelayUpSHA256)
	}
	if eighteenth.DownSHA256 != expectedStaticActorCombatProfileHomewardDelayDownSHA256 {
		t.Fatalf("unexpected combat-profile homeward-delay down checksum: got %q want %q", eighteenth.DownSHA256, expectedStaticActorCombatProfileHomewardDelayDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE static_actor_combat_profiles",
		"ADD COLUMN homeward_delay_ms BIGINT NOT NULL DEFAULT 0",
		"CHECK (homeward_delay_ms = 0 OR (homeward_delay_ms >= 250 AND homeward_delay_ms <= 60000))",
	} {
		if !strings.Contains(eighteenth.UpSQL, want) {
			t.Fatalf("expected combat-profile homeward-delay up migration to contain %q, got:\n%s", want, eighteenth.UpSQL)
		}
	}
	if !strings.Contains(eighteenth.DownSQL, "ALTER TABLE static_actor_combat_profiles DROP COLUMN homeward_delay_ms") {
		t.Fatalf("expected combat-profile homeward-delay down migration to drop homeward_delay_ms, got:\n%s", eighteenth.DownSQL)
	}

	if len(catalog) < 19 {
		t.Fatalf("expected combat-profile max-step migration after homeward-delay, got %d", len(catalog))
	}
	nineteenth := catalog[18]
	if nineteenth.Version != 19 || nineteenth.Name != "static_actor_combat_profile_max_step" {
		t.Fatalf("unexpected nineteenth migration: %#v", nineteenth)
	}
	if nineteenth.UpPath != "0019_static_actor_combat_profile_max_step.up.sql" {
		t.Fatalf("unexpected nineteenth up path: %q", nineteenth.UpPath)
	}
	if nineteenth.DownPath != "0019_static_actor_combat_profile_max_step.down.sql" {
		t.Fatalf("unexpected nineteenth down path: %q", nineteenth.DownPath)
	}
	if nineteenth.UpSHA256 != expectedStaticActorCombatProfileMaxStepUpSHA256 {
		t.Fatalf("unexpected combat-profile max-step up checksum: got %q want %q", nineteenth.UpSHA256, expectedStaticActorCombatProfileMaxStepUpSHA256)
	}
	if nineteenth.DownSHA256 != expectedStaticActorCombatProfileMaxStepDownSHA256 {
		t.Fatalf("unexpected combat-profile max-step down checksum: got %q want %q", nineteenth.DownSHA256, expectedStaticActorCombatProfileMaxStepDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE static_actor_combat_profiles",
		"ADD COLUMN max_step INTEGER NOT NULL DEFAULT 0",
		"CHECK (max_step = 0 OR (max_step >= 1 AND max_step <= 1000))",
	} {
		if !strings.Contains(nineteenth.UpSQL, want) {
			t.Fatalf("expected combat-profile max-step up migration to contain %q, got:\n%s", want, nineteenth.UpSQL)
		}
	}
	if !strings.Contains(nineteenth.DownSQL, "ALTER TABLE static_actor_combat_profiles DROP COLUMN max_step") {
		t.Fatalf("expected combat-profile max-step down migration to drop max_step, got:\n%s", nineteenth.DownSQL)
	}

	if len(catalog) < 20 {
		t.Fatalf("expected combat-profile reaction-delay migration after max-step, got %d", len(catalog))
	}
	twentieth := catalog[19]
	if twentieth.Version != 20 || twentieth.Name != "static_actor_combat_profile_reaction_delay" {
		t.Fatalf("unexpected twentieth migration: %#v", twentieth)
	}
	if twentieth.UpPath != "0020_static_actor_combat_profile_reaction_delay.up.sql" {
		t.Fatalf("unexpected twentieth up path: %q", twentieth.UpPath)
	}
	if twentieth.DownPath != "0020_static_actor_combat_profile_reaction_delay.down.sql" {
		t.Fatalf("unexpected twentieth down path: %q", twentieth.DownPath)
	}
	if twentieth.UpSHA256 != expectedStaticActorCombatProfileReactionDelayUpSHA256 {
		t.Fatalf("unexpected combat-profile reaction-delay up checksum: got %q want %q", twentieth.UpSHA256, expectedStaticActorCombatProfileReactionDelayUpSHA256)
	}
	if twentieth.DownSHA256 != expectedStaticActorCombatProfileReactionDelayDownSHA256 {
		t.Fatalf("unexpected combat-profile reaction-delay down checksum: got %q want %q", twentieth.DownSHA256, expectedStaticActorCombatProfileReactionDelayDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE static_actor_combat_profiles",
		"ADD COLUMN reaction_delay_ms BIGINT NOT NULL DEFAULT 0",
		"CHECK (reaction_delay_ms = 0 OR (reaction_delay_ms >= 250 AND reaction_delay_ms <= 60000))",
	} {
		if !strings.Contains(twentieth.UpSQL, want) {
			t.Fatalf("expected combat-profile reaction-delay up migration to contain %q, got:\n%s", want, twentieth.UpSQL)
		}
	}
	if !strings.Contains(twentieth.DownSQL, "ALTER TABLE static_actor_combat_profiles DROP COLUMN reaction_delay_ms") {
		t.Fatalf("expected combat-profile reaction-delay down migration to drop reaction_delay_ms, got:\n%s", twentieth.DownSQL)
	}

	if len(catalog) < 21 {
		t.Fatalf("expected item-template refine keep_on_fail migration after reaction-delay, got %d", len(catalog))
	}
	twentyFirst := catalog[20]
	if twentyFirst.Version != 21 || twentyFirst.Name != "item_template_refine_keep_on_fail" {
		t.Fatalf("unexpected twenty-first migration: %#v", twentyFirst)
	}
	if twentyFirst.UpPath != "0021_item_template_refine_keep_on_fail.up.sql" {
		t.Fatalf("unexpected twenty-first up path: %q", twentyFirst.UpPath)
	}
	if twentyFirst.DownPath != "0021_item_template_refine_keep_on_fail.down.sql" {
		t.Fatalf("unexpected twenty-first down path: %q", twentyFirst.DownPath)
	}
	if twentyFirst.UpSHA256 != expectedItemTemplateRefineKeepOnFailUpSHA256 {
		t.Fatalf("unexpected item-template refine keep_on_fail up checksum: got %q want %q", twentyFirst.UpSHA256, expectedItemTemplateRefineKeepOnFailUpSHA256)
	}
	if twentyFirst.DownSHA256 != expectedItemTemplateRefineKeepOnFailDownSHA256 {
		t.Fatalf("unexpected item-template refine keep_on_fail down checksum: got %q want %q", twentyFirst.DownSHA256, expectedItemTemplateRefineKeepOnFailDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE item_template_refine_infos",
		"ADD COLUMN keep_on_fail INTEGER NOT NULL DEFAULT 0",
		"keep_on_fail = 0",
		"keep_on_fail = 1 AND probability >= 1 AND probability <= 99",
	} {
		if !strings.Contains(twentyFirst.UpSQL, want) {
			t.Fatalf("expected item-template refine keep_on_fail up migration to contain %q, got:\n%s", want, twentyFirst.UpSQL)
		}
	}
	if !strings.Contains(twentyFirst.DownSQL, "ALTER TABLE item_template_refine_infos DROP COLUMN keep_on_fail") {
		t.Fatalf("expected item-template refine keep_on_fail down migration to drop keep_on_fail, got:\n%s", twentyFirst.DownSQL)
	}

	if len(catalog) < 22 {
		t.Fatalf("expected item-template refine fail_result_vnum migration after keep_on_fail, got %d", len(catalog))
	}
	twentySecond := catalog[21]
	if twentySecond.Version != 22 || twentySecond.Name != "item_template_refine_fail_result_vnum" {
		t.Fatalf("unexpected twenty-second migration: %#v", twentySecond)
	}
	if twentySecond.UpPath != "0022_item_template_refine_fail_result_vnum.up.sql" {
		t.Fatalf("unexpected twenty-second up path: %q", twentySecond.UpPath)
	}
	if twentySecond.DownPath != "0022_item_template_refine_fail_result_vnum.down.sql" {
		t.Fatalf("unexpected twenty-second down path: %q", twentySecond.DownPath)
	}
	if twentySecond.UpSHA256 != expectedItemTemplateRefineFailResultVnumUpSHA256 {
		t.Fatalf("unexpected item-template refine fail_result_vnum up checksum: got %q want %q", twentySecond.UpSHA256, expectedItemTemplateRefineFailResultVnumUpSHA256)
	}
	if twentySecond.DownSHA256 != expectedItemTemplateRefineFailResultVnumDownSHA256 {
		t.Fatalf("unexpected item-template refine fail_result_vnum down checksum: got %q want %q", twentySecond.DownSHA256, expectedItemTemplateRefineFailResultVnumDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE item_template_refine_infos",
		"ADD COLUMN fail_result_vnum BIGINT NOT NULL DEFAULT 0",
		"fail_result_vnum = 0",
		"keep_on_fail = 0",
		"probability >= 1",
		"probability <= 99",
		"fail_result_vnum != vnum",
		"fail_result_vnum != result_vnum",
	} {
		if !strings.Contains(twentySecond.UpSQL, want) {
			t.Fatalf("expected item-template refine fail_result_vnum up migration to contain %q, got:\n%s", want, twentySecond.UpSQL)
		}
	}
	if !strings.Contains(twentySecond.DownSQL, "ALTER TABLE item_template_refine_infos DROP COLUMN fail_result_vnum") {
		t.Fatalf("expected item-template refine fail_result_vnum down migration to drop fail_result_vnum, got:\n%s", twentySecond.DownSQL)
	}

	if len(catalog) < 23 {
		t.Fatalf("expected character myshop unit-prices migration after fail_result_vnum, got %d", len(catalog))
	}
	twentyThird := catalog[22]
	if twentyThird.Version != 23 || twentyThird.Name != "character_myshop_unit_prices" {
		t.Fatalf("unexpected twenty-third migration: %#v", twentyThird)
	}
	if twentyThird.UpPath != "0023_character_myshop_unit_prices.up.sql" {
		t.Fatalf("unexpected twenty-third up path: %q", twentyThird.UpPath)
	}
	if twentyThird.DownPath != "0023_character_myshop_unit_prices.down.sql" {
		t.Fatalf("unexpected twenty-third down path: %q", twentyThird.DownPath)
	}
	if twentyThird.UpSHA256 != expectedCharacterMyShopUnitPricesUpSHA256 {
		t.Fatalf("unexpected character myshop unit-prices up checksum: got %q want %q", twentyThird.UpSHA256, expectedCharacterMyShopUnitPricesUpSHA256)
	}
	if twentyThird.DownSHA256 != expectedCharacterMyShopUnitPricesDownSHA256 {
		t.Fatalf("unexpected character myshop unit-prices down checksum: got %q want %q", twentyThird.DownSHA256, expectedCharacterMyShopUnitPricesDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE character_myshop_unit_prices",
		"PRIMARY KEY (character_id, vnum)",
		"FOREIGN KEY (character_id) REFERENCES characters(id)",
		"CHECK (character_id > 0)",
		"vnum > 0 AND vnum <= 4294967295",
		"unit_price >= 0 AND unit_price <= 4294967295",
		"CREATE INDEX character_myshop_unit_prices_character_index",
	} {
		if !strings.Contains(twentyThird.UpSQL, want) {
			t.Fatalf("expected character myshop unit-prices up migration to contain %q, got:\n%s", want, twentyThird.UpSQL)
		}
	}
	if !strings.Contains(twentyThird.DownSQL, "DROP TABLE character_myshop_unit_prices") {
		t.Fatalf("expected character myshop unit-prices down migration to drop table, got:\n%s", twentyThird.DownSQL)
	}

	if len(catalog) < 24 {
		t.Fatalf("expected character item instance-sockets migration after myshop unit-prices, got %d", len(catalog))
	}
	twentyFourth := catalog[23]
	if twentyFourth.Version != 24 || twentyFourth.Name != "character_item_instance_sockets" {
		t.Fatalf("unexpected twenty-fourth migration: %#v", twentyFourth)
	}
	if twentyFourth.UpPath != "0024_character_item_instance_sockets.up.sql" {
		t.Fatalf("unexpected twenty-fourth up path: %q", twentyFourth.UpPath)
	}
	if twentyFourth.DownPath != "0024_character_item_instance_sockets.down.sql" {
		t.Fatalf("unexpected twenty-fourth down path: %q", twentyFourth.DownPath)
	}
	if twentyFourth.UpSHA256 != expectedCharacterItemInstanceSocketsUpSHA256 {
		t.Fatalf("unexpected character item instance-sockets up checksum: got %q want %q", twentyFourth.UpSHA256, expectedCharacterItemInstanceSocketsUpSHA256)
	}
	if twentyFourth.DownSHA256 != expectedCharacterItemInstanceSocketsDownSHA256 {
		t.Fatalf("unexpected character item instance-sockets down checksum: got %q want %q", twentyFourth.DownSHA256, expectedCharacterItemInstanceSocketsDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE character_inventory_items",
		"ALTER TABLE character_equipment_items",
		"ADD COLUMN has_sockets INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket0 INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket1 INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket2 INTEGER NOT NULL DEFAULT 0",
		"has_sockets = 1 OR (socket0 = 0 AND socket1 = 0 AND socket2 = 0)",
	} {
		if !strings.Contains(twentyFourth.UpSQL, want) {
			t.Fatalf("expected character item instance-sockets up migration to contain %q, got:\n%s", want, twentyFourth.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE character_equipment_items DROP COLUMN socket2",
		"ALTER TABLE character_equipment_items DROP COLUMN has_sockets",
		"ALTER TABLE character_inventory_items DROP COLUMN socket2",
		"ALTER TABLE character_inventory_items DROP COLUMN has_sockets",
	} {
		if !strings.Contains(twentyFourth.DownSQL, want) {
			t.Fatalf("expected character item instance-sockets down migration to contain %q, got:\n%s", want, twentyFourth.DownSQL)
		}
	}

	if len(catalog) < 25 {
		t.Fatalf("expected character safebox item instance-sockets migration after character item instance-sockets, got %d", len(catalog))
	}
	twentyFifth := catalog[24]
	if twentyFifth.Version != 25 || twentyFifth.Name != "character_safebox_item_instance_sockets" {
		t.Fatalf("unexpected twenty-fifth migration: %#v", twentyFifth)
	}
	if twentyFifth.UpPath != "0025_character_safebox_item_instance_sockets.up.sql" {
		t.Fatalf("unexpected twenty-fifth up path: %q", twentyFifth.UpPath)
	}
	if twentyFifth.DownPath != "0025_character_safebox_item_instance_sockets.down.sql" {
		t.Fatalf("unexpected twenty-fifth down path: %q", twentyFifth.DownPath)
	}
	if twentyFifth.UpSHA256 != expectedCharacterSafeboxItemInstanceSocketsUpSHA256 {
		t.Fatalf("unexpected character safebox item instance-sockets up checksum: got %q want %q", twentyFifth.UpSHA256, expectedCharacterSafeboxItemInstanceSocketsUpSHA256)
	}
	if twentyFifth.DownSHA256 != expectedCharacterSafeboxItemInstanceSocketsDownSHA256 {
		t.Fatalf("unexpected character safebox item instance-sockets down checksum: got %q want %q", twentyFifth.DownSHA256, expectedCharacterSafeboxItemInstanceSocketsDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE character_safebox_items",
		"ADD COLUMN has_sockets INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket0 INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket1 INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket2 INTEGER NOT NULL DEFAULT 0",
		"has_sockets = 1 OR (socket0 = 0 AND socket1 = 0 AND socket2 = 0)",
	} {
		if !strings.Contains(twentyFifth.UpSQL, want) {
			t.Fatalf("expected character safebox item instance-sockets up migration to contain %q, got:\n%s", want, twentyFifth.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE character_safebox_items DROP COLUMN socket2",
		"ALTER TABLE character_safebox_items DROP COLUMN has_sockets",
	} {
		if !strings.Contains(twentyFifth.DownSQL, want) {
			t.Fatalf("expected character safebox item instance-sockets down migration to contain %q, got:\n%s", want, twentyFifth.DownSQL)
		}
	}

	if len(catalog) < 26 {
		t.Fatalf("expected bootstrap ground item instance-sockets migration after character safebox item instance-sockets, got %d", len(catalog))
	}
	twentySixth := catalog[25]
	if twentySixth.Version != 26 || twentySixth.Name != "bootstrap_ground_item_instance_sockets" {
		t.Fatalf("unexpected twenty-sixth migration: %#v", twentySixth)
	}
	if twentySixth.UpPath != "0026_bootstrap_ground_item_instance_sockets.up.sql" {
		t.Fatalf("unexpected twenty-sixth up path: %q", twentySixth.UpPath)
	}
	if twentySixth.DownPath != "0026_bootstrap_ground_item_instance_sockets.down.sql" {
		t.Fatalf("unexpected twenty-sixth down path: %q", twentySixth.DownPath)
	}
	if twentySixth.UpSHA256 != expectedBootstrapGroundItemInstanceSocketsUpSHA256 {
		t.Fatalf("unexpected bootstrap ground item instance-sockets up checksum: got %q want %q", twentySixth.UpSHA256, expectedBootstrapGroundItemInstanceSocketsUpSHA256)
	}
	if twentySixth.DownSHA256 != expectedBootstrapGroundItemInstanceSocketsDownSHA256 {
		t.Fatalf("unexpected bootstrap ground item instance-sockets down checksum: got %q want %q", twentySixth.DownSHA256, expectedBootstrapGroundItemInstanceSocketsDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE bootstrap_ground_items",
		"ADD COLUMN has_sockets INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket0 INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket1 INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN socket2 INTEGER NOT NULL DEFAULT 0",
		"has_sockets = 1 OR (socket0 = 0 AND socket1 = 0 AND socket2 = 0)",
	} {
		if !strings.Contains(twentySixth.UpSQL, want) {
			t.Fatalf("expected bootstrap ground item instance-sockets up migration to contain %q, got:\n%s", want, twentySixth.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE bootstrap_ground_items DROP COLUMN socket2",
		"ALTER TABLE bootstrap_ground_items DROP COLUMN has_sockets",
	} {
		if !strings.Contains(twentySixth.DownSQL, want) {
			t.Fatalf("expected bootstrap ground item instance-sockets down migration to contain %q, got:\n%s", want, twentySixth.DownSQL)
		}
	}

	if len(catalog) < 27 {
		t.Fatalf("expected character item instance-attributes migration after bootstrap ground item instance-sockets, got %d", len(catalog))
	}
	twentySeventh := catalog[26]
	if twentySeventh.Version != 27 || twentySeventh.Name != "character_item_instance_attributes" {
		t.Fatalf("unexpected twenty-seventh migration: %#v", twentySeventh)
	}
	if twentySeventh.UpPath != "0027_character_item_instance_attributes.up.sql" {
		t.Fatalf("unexpected twenty-seventh up path: %q", twentySeventh.UpPath)
	}
	if twentySeventh.DownPath != "0027_character_item_instance_attributes.down.sql" {
		t.Fatalf("unexpected twenty-seventh down path: %q", twentySeventh.DownPath)
	}
	if twentySeventh.UpSHA256 != expectedCharacterItemInstanceAttributesUpSHA256 {
		t.Fatalf("unexpected character item instance-attributes up checksum: got %q want %q", twentySeventh.UpSHA256, expectedCharacterItemInstanceAttributesUpSHA256)
	}
	if twentySeventh.DownSHA256 != expectedCharacterItemInstanceAttributesDownSHA256 {
		t.Fatalf("unexpected character item instance-attributes down checksum: got %q want %q", twentySeventh.DownSHA256, expectedCharacterItemInstanceAttributesDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE character_inventory_items",
		"ALTER TABLE character_equipment_items",
		"ADD COLUMN has_attributes INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr0_type INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr0_value INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr6_type INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr6_value INTEGER NOT NULL DEFAULT 0",
		"has_attributes = 1",
		"attr0_type = 0 AND attr0_value = 0",
		"attr6_type = 0 AND attr6_value = 0",
	} {
		if !strings.Contains(twentySeventh.UpSQL, want) {
			t.Fatalf("expected character item instance-attributes up migration to contain %q, got:\n%s", want, twentySeventh.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE character_equipment_items DROP COLUMN attr6_value",
		"ALTER TABLE character_equipment_items DROP COLUMN has_attributes",
		"ALTER TABLE character_inventory_items DROP COLUMN attr6_value",
		"ALTER TABLE character_inventory_items DROP COLUMN has_attributes",
	} {
		if !strings.Contains(twentySeventh.DownSQL, want) {
			t.Fatalf("expected character item instance-attributes down migration to contain %q, got:\n%s", want, twentySeventh.DownSQL)
		}
	}

	if len(catalog) < 28 {
		t.Fatalf("expected character safebox item instance-attributes migration after character item instance-attributes, got %d", len(catalog))
	}
	twentyEighth := catalog[27]
	if twentyEighth.Version != 28 || twentyEighth.Name != "character_safebox_item_instance_attributes" {
		t.Fatalf("unexpected twenty-eighth migration: %#v", twentyEighth)
	}
	if twentyEighth.UpPath != "0028_character_safebox_item_instance_attributes.up.sql" {
		t.Fatalf("unexpected twenty-eighth up path: %q", twentyEighth.UpPath)
	}
	if twentyEighth.DownPath != "0028_character_safebox_item_instance_attributes.down.sql" {
		t.Fatalf("unexpected twenty-eighth down path: %q", twentyEighth.DownPath)
	}
	if twentyEighth.UpSHA256 != expectedCharacterSafeboxItemInstanceAttributesUpSHA256 {
		t.Fatalf("unexpected character safebox item instance-attributes up checksum: got %q want %q", twentyEighth.UpSHA256, expectedCharacterSafeboxItemInstanceAttributesUpSHA256)
	}
	if twentyEighth.DownSHA256 != expectedCharacterSafeboxItemInstanceAttributesDownSHA256 {
		t.Fatalf("unexpected character safebox item instance-attributes down checksum: got %q want %q", twentyEighth.DownSHA256, expectedCharacterSafeboxItemInstanceAttributesDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE character_safebox_items",
		"ADD COLUMN has_attributes INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr0_type INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr0_value INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr6_type INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr6_value INTEGER NOT NULL DEFAULT 0",
		"has_attributes = 1",
		"attr0_type = 0 AND attr0_value = 0",
		"attr6_type = 0 AND attr6_value = 0",
	} {
		if !strings.Contains(twentyEighth.UpSQL, want) {
			t.Fatalf("expected character safebox item instance-attributes up migration to contain %q, got:\n%s", want, twentyEighth.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE character_safebox_items DROP COLUMN attr6_value",
		"ALTER TABLE character_safebox_items DROP COLUMN has_attributes",
	} {
		if !strings.Contains(twentyEighth.DownSQL, want) {
			t.Fatalf("expected character safebox item instance-attributes down migration to contain %q, got:\n%s", want, twentyEighth.DownSQL)
		}
	}

	if len(catalog) < 29 {
		t.Fatalf("expected bootstrap ground item instance-attributes migration after character safebox item instance-attributes, got %d", len(catalog))
	}
	twentyNinth := catalog[28]
	if twentyNinth.Version != 29 || twentyNinth.Name != "bootstrap_ground_item_instance_attributes" {
		t.Fatalf("unexpected twenty-ninth migration: %#v", twentyNinth)
	}
	if twentyNinth.UpPath != "0029_bootstrap_ground_item_instance_attributes.up.sql" {
		t.Fatalf("unexpected twenty-ninth up path: %q", twentyNinth.UpPath)
	}
	if twentyNinth.DownPath != "0029_bootstrap_ground_item_instance_attributes.down.sql" {
		t.Fatalf("unexpected twenty-ninth down path: %q", twentyNinth.DownPath)
	}
	if twentyNinth.UpSHA256 != expectedBootstrapGroundItemInstanceAttributesUpSHA256 {
		t.Fatalf("unexpected bootstrap ground item instance-attributes up checksum: got %q want %q", twentyNinth.UpSHA256, expectedBootstrapGroundItemInstanceAttributesUpSHA256)
	}
	if twentyNinth.DownSHA256 != expectedBootstrapGroundItemInstanceAttributesDownSHA256 {
		t.Fatalf("unexpected bootstrap ground item instance-attributes down checksum: got %q want %q", twentyNinth.DownSHA256, expectedBootstrapGroundItemInstanceAttributesDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE bootstrap_ground_items",
		"ADD COLUMN has_attributes INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr0_type INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr0_value INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr6_type INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN attr6_value INTEGER NOT NULL DEFAULT 0",
		"has_attributes = 1",
		"attr0_type = 0 AND attr0_value = 0",
		"attr6_type = 0 AND attr6_value = 0",
	} {
		if !strings.Contains(twentyNinth.UpSQL, want) {
			t.Fatalf("expected bootstrap ground item instance-attributes up migration to contain %q, got:\n%s", want, twentyNinth.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE bootstrap_ground_items DROP COLUMN attr6_value",
		"ALTER TABLE bootstrap_ground_items DROP COLUMN has_attributes",
	} {
		if !strings.Contains(twentyNinth.DownSQL, want) {
			t.Fatalf("expected bootstrap ground item instance-attributes down migration to contain %q, got:\n%s", want, twentyNinth.DownSQL)
		}
	}

	if len(catalog) < 30 {
		t.Fatalf("expected bootstrap ground item ownership-timer migration after bootstrap ground item instance-attributes, got %d", len(catalog))
	}
	thirtieth := catalog[29]
	if thirtieth.Version != 30 || thirtieth.Name != "bootstrap_ground_item_ownership_timer" {
		t.Fatalf("unexpected thirtieth migration: %#v", thirtieth)
	}
	if thirtieth.UpPath != "0030_bootstrap_ground_item_ownership_timer.up.sql" {
		t.Fatalf("unexpected thirtieth up path: %q", thirtieth.UpPath)
	}
	if thirtieth.DownPath != "0030_bootstrap_ground_item_ownership_timer.down.sql" {
		t.Fatalf("unexpected thirtieth down path: %q", thirtieth.DownPath)
	}
	if thirtieth.UpSHA256 != expectedBootstrapGroundItemOwnershipTimerUpSHA256 {
		t.Fatalf("unexpected bootstrap ground item ownership-timer up checksum: got %q want %q", thirtieth.UpSHA256, expectedBootstrapGroundItemOwnershipTimerUpSHA256)
	}
	if thirtieth.DownSHA256 != expectedBootstrapGroundItemOwnershipTimerDownSHA256 {
		t.Fatalf("unexpected bootstrap ground item ownership-timer down checksum: got %q want %q", thirtieth.DownSHA256, expectedBootstrapGroundItemOwnershipTimerDownSHA256)
	}
	for _, want := range []string{
		"ALTER TABLE bootstrap_ground_items",
		"ADD COLUMN ownership_exclusive INTEGER NOT NULL DEFAULT 0",
		"ADD COLUMN ownership_expires_at TEXT",
		"ADD COLUMN despawn_at TEXT",
		"ownership_exclusive IN (0, 1)",
		"ownership_exclusive = 0 AND ownership_expires_at IS NULL",
		"ownership_exclusive = 1",
		"ownership_expires_at <= despawn_at",
	} {
		if !strings.Contains(thirtieth.UpSQL, want) {
			t.Fatalf("expected bootstrap ground item ownership-timer up migration to contain %q, got:\n%s", want, thirtieth.UpSQL)
		}
	}
	for _, want := range []string{
		"ALTER TABLE bootstrap_ground_items DROP COLUMN despawn_at",
		"ALTER TABLE bootstrap_ground_items DROP COLUMN ownership_expires_at",
		"ALTER TABLE bootstrap_ground_items DROP COLUMN ownership_exclusive",
	} {
		if !strings.Contains(thirtieth.DownSQL, want) {
			t.Fatalf("expected bootstrap ground item ownership-timer down migration to contain %q, got:\n%s", want, thirtieth.DownSQL)
		}
	}

	if len(catalog) < 31 {
		t.Fatalf("expected cube-recipe-state migration after bootstrap ground item ownership-timer, got %d", len(catalog))
	}
	thirtyFirst := catalog[30]
	if thirtyFirst.Version != 31 || thirtyFirst.Name != "cube_recipe_state" {
		t.Fatalf("unexpected thirty-first migration: %#v", thirtyFirst)
	}
	if thirtyFirst.UpPath != "0031_cube_recipe_state.up.sql" {
		t.Fatalf("unexpected thirty-first up path: %q", thirtyFirst.UpPath)
	}
	if thirtyFirst.DownPath != "0031_cube_recipe_state.down.sql" {
		t.Fatalf("unexpected thirty-first down path: %q", thirtyFirst.DownPath)
	}
	if thirtyFirst.UpSHA256 != expectedCubeRecipeStateUpSHA256 {
		t.Fatalf("unexpected cube-recipe-state up checksum: got %q want %q", thirtyFirst.UpSHA256, expectedCubeRecipeStateUpSHA256)
	}
	if thirtyFirst.DownSHA256 != expectedCubeRecipeStateDownSHA256 {
		t.Fatalf("unexpected cube-recipe-state down checksum: got %q want %q", thirtyFirst.DownSHA256, expectedCubeRecipeStateDownSHA256)
	}
	for _, want := range []string{
		"CREATE TABLE cube_recipe_npcs",
		"CREATE TABLE cube_recipes",
		"CREATE TABLE cube_recipe_materials",
		"CREATE TABLE cube_recipe_material_options",
		"PRIMARY KEY (npc_vnum, position)",
		"PRIMARY KEY (npc_vnum, recipe_position, material_position)",
		"PRIMARY KEY (npc_vnum, recipe_position, option_index, material_position)",
		"FOREIGN KEY (npc_vnum) REFERENCES cube_recipe_npcs(npc_vnum)",
		"FOREIGN KEY (npc_vnum, recipe_position) REFERENCES cube_recipes(npc_vnum, position)",
		"CHECK (percent >= 0 AND percent <= 100)",
		"CHECK (reward_count > 0 AND reward_count <= 65535)",
		"CHECK (gold >= 0 AND gold <= 9223372036854775807)",
	} {
		if !strings.Contains(thirtyFirst.UpSQL, want) {
			t.Fatalf("expected cube-recipe-state up migration to contain %q, got:\n%s", want, thirtyFirst.UpSQL)
		}
	}
	for _, want := range []string{
		"DROP TABLE cube_recipe_material_options",
		"DROP TABLE cube_recipe_materials",
		"DROP TABLE cube_recipes",
		"DROP TABLE cube_recipe_npcs",
	} {
		if !strings.Contains(thirtyFirst.DownSQL, want) {
			t.Fatalf("expected cube-recipe-state down migration to contain %q, got:\n%s", want, thirtyFirst.DownSQL)
		}
	}

	for i, migration := range catalog {
		wantVersion := i + 1
		if migration.Version != wantVersion {
			t.Fatalf("catalog is not contiguous at index %d: got version %d want %d", i, migration.Version, wantVersion)
		}
		if strings.TrimSpace(migration.UpSQL) == "" || strings.TrimSpace(migration.DownSQL) == "" {
			t.Fatalf("migration %04d has empty SQL body", migration.Version)
		}
		if migration.UpSHA256 != testSHA256Hex(migration.UpSQL) {
			t.Fatalf("migration %04d has stale up checksum", migration.Version)
		}
		if migration.DownSHA256 != testSHA256Hex(migration.DownSQL) {
			t.Fatalf("migration %04d has stale down checksum", migration.Version)
		}
	}
}

func TestCatalogSummaryReturnsMetadataOnlyDeterministicRows(t *testing.T) {
	catalog := testCatalog(t,
		bootstrapSchemaMigration(),
		testMigration{
			version:  2,
			name:     "accounts",
			upPath:   "0002_accounts.up.sql",
			downPath: "0002_accounts.down.sql",
			upSQL:    "-- go-metin2 migration: 0002 accounts up\nCREATE TABLE accounts (login TEXT PRIMARY KEY);\n",
			downSQL:  "-- go-metin2 migration: 0002 accounts down\nDROP TABLE accounts;\n",
		},
	)

	summary, err := CatalogSummary(catalog)
	if err != nil {
		t.Fatalf("catalog summary: %v", err)
	}
	if summary.Format != CatalogSummaryFormat {
		t.Fatalf("unexpected catalog summary format: %#v", summary)
	}
	if summary.LatestVersion != 2 {
		t.Fatalf("expected latest version 2, got %#v", summary)
	}
	if len(summary.Migrations) != 2 {
		t.Fatalf("expected two catalog summary rows, got %#v", summary.Migrations)
	}
	first := summary.Migrations[0]
	if first.Version != 1 || first.Name != "bootstrap_schema_migrations" || first.UpPath != "0001_bootstrap_schema_migrations.up.sql" || first.DownPath != "0001_bootstrap_schema_migrations.down.sql" || first.UpSHA256 != catalog[0].UpSHA256 || first.DownSHA256 != catalog[0].DownSHA256 {
		t.Fatalf("unexpected first catalog summary row: %#v", first)
	}
	second := summary.Migrations[1]
	if second.Version != 2 || second.Name != "accounts" || second.UpPath != "0002_accounts.up.sql" || second.DownPath != "0002_accounts.down.sql" || second.UpSHA256 != catalog[1].UpSHA256 || second.DownSHA256 != catalog[1].DownSHA256 {
		t.Fatalf("unexpected second catalog summary row: %#v", second)
	}

	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal catalog summary: %v", err)
	}
	body := string(raw)
	for _, forbidden := range []string{"CREATE TABLE", "DROP TABLE", "UpSQL", "DownSQL"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("catalog summary must not expose executable SQL marker %q, got %s", forbidden, body)
		}
	}
}

func TestCatalogSummaryUsesBuiltInCatalog(t *testing.T) {
	summary, err := BuiltInCatalogSummary()
	if err != nil {
		t.Fatalf("built-in catalog summary: %v", err)
	}
	if summary.Format != CatalogSummaryFormat || summary.LatestVersion != 32 {
		t.Fatalf("unexpected built-in catalog summary: %#v", summary)
	}
	if len(summary.Migrations) != summary.LatestVersion {
		t.Fatalf("expected one row per built-in migration, got latest=%d rows=%d", summary.LatestVersion, len(summary.Migrations))
	}
	if summary.Migrations[0].Version != 1 || summary.Migrations[0].Name != "bootstrap_schema_migrations" {
		t.Fatalf("unexpected first built-in catalog summary row: %#v", summary.Migrations[0])
	}
	latest := summary.Migrations[len(summary.Migrations)-1]
	if latest.Version != summary.LatestVersion || latest.Name != "static_actor_combat_profile_roam_delay" || latest.UpPath != "0032_static_actor_combat_profile_roam_delay.up.sql" {
		t.Fatalf("unexpected latest built-in catalog summary row: %#v", latest)
	}
}

func TestLoadCatalogRejectsInvalidStates(t *testing.T) {
	base := bootstrapSchemaMigration()
	future := testMigration{
		version:  3,
		name:     "future_table",
		upPath:   "0003_future_table.up.sql",
		downPath: "0003_future_table.down.sql",
		upSQL:    "-- go-metin2 migration: 0003 future_table up\nCREATE TABLE future_table (id INTEGER);\n",
		downSQL:  "-- go-metin2 migration: 0003 future_table down\nDROP TABLE future_table;\n",
	}

	cases := []struct {
		name string
		fsys fstest.MapFS
	}{
		{
			name: "missing manifest",
			fsys: fstest.MapFS{
				base.upPath:   {Data: []byte(base.upSQL)},
				base.downPath: {Data: []byte(base.downSQL)},
			},
		},
		{
			name: "malformed manifest json",
			fsys: withManifestData(mapFSFor(base), []byte("{not-json")),
		},
		{
			name: "manifest unknown field",
			fsys: withManifestData(mapFSFor(base), []byte(`{"format":"go-metin2-migration-manifest-v1","migrations":[],"extra":true}`)),
		},
		{
			name: "manifest trailing json",
			fsys: withManifestData(mapFSFor(base), []byte(strings.TrimSpace(manifestFor(base))+"\n{}\n")),
		},
		{
			name: "manifest checksum mismatch",
			fsys: withManifestData(mapFSFor(base), []byte(strings.Replace(manifestFor(base), testSHA256Hex(base.upSQL), strings.Repeat("0", 64), 1))),
		},
		{
			name: "manifest missing catalog entry",
			fsys: withManifestData(mapFSFor(base), []byte(manifestFor())),
		},
		{
			name: "malformed sql filename",
			fsys: withExtraFile(mapFSFor(base), "1_bootstrap_schema_migrations.up.sql", base.upSQL),
		},
		{
			name: "missing down pair",
			fsys: withDeletedFile(mapFSFor(base), base.downPath),
		},
		{
			name: "mismatched pair names",
			fsys: mismatchedPairFS(),
		},
		{
			name: "version gap",
			fsys: mapFSFor(base, future),
		},
		{
			name: "empty sql body",
			fsys: mapFSFor(testMigration{
				version:  1,
				name:     base.name,
				upPath:   base.upPath,
				downPath: base.downPath,
				upSQL:    "\n\t ",
				downSQL:  base.downSQL,
			}),
		},
		{
			name: "missing header",
			fsys: mapFSFor(testMigration{
				version:  1,
				name:     base.name,
				upPath:   base.upPath,
				downPath: base.downPath,
				upSQL:    "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY);\n",
				downSQL:  base.downSQL,
			}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadCatalog(tc.fsys)
			if !errors.Is(err, ErrInvalidCatalog) {
				t.Fatalf("expected ErrInvalidCatalog, got %v", err)
			}
		})
	}
}

func TestLoadCatalogReturnsDeterministicOrder(t *testing.T) {
	catalog, err := LoadCatalog(mapFSFor(
		bootstrapSchemaMigration(),
		testMigration{
			version:  2,
			name:     "accounts",
			upPath:   "0002_accounts.up.sql",
			downPath: "0002_accounts.down.sql",
			upSQL:    "-- go-metin2 migration: 0002 accounts up\nCREATE TABLE accounts (login TEXT PRIMARY KEY);\n",
			downSQL:  "-- go-metin2 migration: 0002 accounts down\nDROP TABLE accounts;\n",
		},
	))
	if err != nil {
		t.Fatalf("expected catalog to validate: %v", err)
	}
	if len(catalog) != 2 {
		t.Fatalf("unexpected catalog length: %d", len(catalog))
	}
	if catalog[0].Version != 1 || catalog[0].Name != "bootstrap_schema_migrations" {
		t.Fatalf("unexpected first migration: %#v", catalog[0])
	}
	if catalog[1].Version != 2 || catalog[1].Name != "accounts" {
		t.Fatalf("unexpected second migration: %#v", catalog[1])
	}
	if catalog[1].UpSHA256 != testSHA256Hex(catalog[1].UpSQL) {
		t.Fatalf("unexpected second migration up checksum: %q", catalog[1].UpSHA256)
	}
}

type testMigration struct {
	version  int
	name     string
	upPath   string
	downPath string
	upSQL    string
	downSQL  string
}

func bootstrapSchemaMigration() testMigration {
	return testMigration{
		version:  1,
		name:     "bootstrap_schema_migrations",
		upPath:   "0001_bootstrap_schema_migrations.up.sql",
		downPath: "0001_bootstrap_schema_migrations.down.sql",
		upSQL: "-- go-metin2 migration: 0001 bootstrap_schema_migrations up\n" +
			"CREATE TABLE schema_migrations (\n" +
			"    version INTEGER PRIMARY KEY,\n" +
			"    name TEXT NOT NULL,\n" +
			"    up_sha256 TEXT NOT NULL,\n" +
			"    applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP\n" +
			");\n",
		downSQL: "-- go-metin2 migration: 0001 bootstrap_schema_migrations down\nDROP TABLE schema_migrations;\n",
	}
}

func mapFSFor(migrations ...testMigration) fstest.MapFS {
	fsys := make(fstest.MapFS, len(migrations)*2+1)
	for _, migration := range migrations {
		fsys[migration.upPath] = &fstest.MapFile{Data: []byte(migration.upSQL)}
		fsys[migration.downPath] = &fstest.MapFile{Data: []byte(migration.downSQL)}
	}
	fsys[testManifestFilename] = &fstest.MapFile{Data: []byte(manifestFor(migrations...))}
	return fsys
}

func manifestFor(migrations ...testMigration) string {
	type entry struct {
		Version    int    `json:"version"`
		Name       string `json:"name"`
		UpPath     string `json:"up_path"`
		DownPath   string `json:"down_path"`
		UpSHA256   string `json:"up_sha256"`
		DownSHA256 string `json:"down_sha256"`
	}
	payload := struct {
		Format     string  `json:"format"`
		Migrations []entry `json:"migrations"`
	}{
		Format: "go-metin2-migration-manifest-v1",
	}
	for _, migration := range migrations {
		payload.Migrations = append(payload.Migrations, entry{
			Version:    migration.version,
			Name:       migration.name,
			UpPath:     migration.upPath,
			DownPath:   migration.downPath,
			UpSHA256:   testSHA256Hex(migration.upSQL),
			DownSHA256: testSHA256Hex(migration.downSQL),
		})
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		panic(fmt.Sprintf("marshal test migration manifest: %v", err))
	}
	return string(raw) + "\n"
}

func withManifestData(fsys fstest.MapFS, data []byte) fstest.MapFS {
	fsys[testManifestFilename] = &fstest.MapFile{Data: data}
	return fsys
}

func withExtraFile(fsys fstest.MapFS, path, body string) fstest.MapFS {
	fsys[path] = &fstest.MapFile{Data: []byte(body)}
	return fsys
}

func withDeletedFile(fsys fstest.MapFS, path string) fstest.MapFS {
	delete(fsys, path)
	return fsys
}

func mismatchedPairFS() fstest.MapFS {
	up := "-- go-metin2 migration: 0001 bootstrap_schema_migrations up\nCREATE TABLE schema_migrations (version INTEGER PRIMARY KEY);\n"
	down := "-- go-metin2 migration: 0001 other_name down\nDROP TABLE schema_migrations;\n"
	migration := testMigration{
		version:  1,
		name:     "bootstrap_schema_migrations",
		upPath:   "0001_bootstrap_schema_migrations.up.sql",
		downPath: "0001_other_name.down.sql",
		upSQL:    up,
		downSQL:  down,
	}
	return mapFSFor(migration)
}

func testSHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
