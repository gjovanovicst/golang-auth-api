-- v2.0 tenancy: register the organisation app-access confirmation email type and seed
-- its default global template so it is manageable in the email admin UI. The email
-- service also has a hardcoded fallback template, so sending works even if this row is
-- removed manually; the type is what makes the content admin-editable.

INSERT INTO email_types (code, name, description, default_subject, variables, is_system, is_active) VALUES (
    'app_access_confirmation',
    'Application Access Confirmation',
    'Sent when an existing organisation user is given access to another application and must confirm ownership of their email address. The single-use link adds the application membership.',
    'Confirm access to {{.AppName}}',
    '[{"name": "app_name", "description": "Application name", "required": true},
      {"name": "user_email", "description": "User email address", "required": true},
      {"name": "access_link", "description": "Single-use application access confirmation URL", "required": true},
      {"name": "expiration_minutes", "description": "Link expiration time in minutes", "required": false}]'::jsonb,
    TRUE,
    TRUE
)
ON CONFLICT (code) DO NOTHING;

INSERT INTO email_templates (app_id, email_type_id, name, subject, body_html, body_text, template_engine, is_active)
SELECT
    NULL,
    et.id,
    'Default Application Access Confirmation',
    'Confirm access to {{.AppName}}',
    $html$<!DOCTYPE html>
<html>
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Confirm Access</title></head>
<body style="margin:0;padding:0;background-color:#f4f7fa;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Arial,sans-serif;">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="background-color:#f4f7fa;padding:40px 0;">
<tr><td align="center">
<table role="presentation" width="600" cellspacing="0" cellpadding="0" style="background-color:#ffffff;border-radius:8px;overflow:hidden;">
  <tr><td style="background-color:#4f46e5;padding:32px 40px;text-align:center;">
    <h1 style="color:#ffffff;margin:0;font-size:24px;">{{.AppName}}</h1>
  </td></tr>
  <tr><td style="padding:40px;">
    <h2 style="color:#1a1a2e;margin:0 0 16px;font-size:20px;">Confirm access to {{.AppName}}</h2>
    <p style="color:#4a5568;font-size:16px;line-height:1.6;margin:0 0 24px;">
      An account with this email already exists in your organisation. Confirm to add access to {{.AppName}}.
    </p>
    <table role="presentation" cellspacing="0" cellpadding="0" style="margin:0 auto 24px;">
    <tr><td style="background-color:#4f46e5;border-radius:6px;">
      <a href="{{.AccessLink}}" style="display:inline-block;padding:14px 32px;color:#ffffff;text-decoration:none;font-size:16px;font-weight:600;">Confirm Access</a>
    </td></tr>
    </table>
    <p style="color:#718096;font-size:14px;line-height:1.5;margin:0 0 8px;">If the button doesn't work, copy and paste this link into your browser:</p>
    <p style="color:#4f46e5;font-size:14px;word-break:break-all;margin:0 0 24px;">{{.AccessLink}}</p>
    <p style="color:#a0aec0;font-size:13px;margin:0;">If you did not request access, you can safely ignore this email.</p>
  </td></tr>
  <tr><td style="background-color:#f8fafc;padding:24px 40px;text-align:center;border-top:1px solid #e2e8f0;">
    <p style="color:#a0aec0;font-size:12px;margin:0;">This email was sent by {{.AppName}}. Please do not reply to this email.</p>
  </td></tr>
</table>
</td></tr>
</table>
</body>
</html>$html$,
    $text$Confirm access to {{.AppName}}

An account with this email already exists in your organisation. Confirm to add access to {{.AppName}}:
{{.AccessLink}}

This link expires in {{.ExpirationMinutes}} minutes. If you did not request access, you can ignore this email.$text$,
    'go_template',
    TRUE
FROM email_types et
WHERE et.code = 'app_access_confirmation'
  AND NOT EXISTS (
      SELECT 1 FROM email_templates t
      WHERE t.email_type_id = et.id AND t.app_id IS NULL
  );
