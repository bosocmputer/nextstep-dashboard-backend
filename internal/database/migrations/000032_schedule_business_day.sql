alter table notification_schedules
  add column business_day_cutoff time,
  drop constraint notification_schedules_period_preset_check,
  add constraint notification_schedules_period_preset_check
    check (period_preset in ('YESTERDAY', 'TODAY_TO_NOW', 'MONTH_TO_DATE', 'AS_OF_RUN', 'BUSINESS_DAY')),
  add constraint notification_schedules_business_day_cutoff_check
    check ((period_preset = 'BUSINESS_DAY') = (business_day_cutoff is not null));

alter table report_runs
  drop constraint report_runs_period_preset_check,
  add constraint report_runs_period_preset_check
    check (period_preset in ('YESTERDAY', 'TODAY_TO_NOW', 'MONTH_TO_DATE', 'AS_OF_RUN', 'CUSTOM', 'BUSINESS_DAY'));
