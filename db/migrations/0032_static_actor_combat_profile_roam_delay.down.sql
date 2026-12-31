-- go-metin2 migration: 0032 static_actor_combat_profile_roam_delay down
ALTER TABLE static_actor_combat_profiles DROP COLUMN roam_delay_ms;
