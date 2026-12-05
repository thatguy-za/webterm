-- Staying signed in through restarts is now on unless turned off. Off used to be stored as ''.
UPDATE settings SET value='0' WHERE key='keep_sessions' AND value='';
