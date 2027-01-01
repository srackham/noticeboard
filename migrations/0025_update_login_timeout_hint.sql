-- 0025_update_login_timeout_hint: match the renamed Administration time-out field.

UPDATE hints
SET hint = 'Administration idle time-out in minutes'
WHERE form = 'settings' AND field = 'login_timeout';
