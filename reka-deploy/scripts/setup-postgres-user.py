#!/usr/bin/env python3
"""Create reka database role and database in local postgresql."""
import argparse
from pathlib import Path
import subprocess
import sys


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--password-file", type=Path, required=True)
    args = p.parse_args()

    secret = args.password_file.read_text().strip()
    if len(secret) < 32 or '\n' in secret or '\r' in secret:
        raise SystemExit('Database password must contain at least 32 characters')
    q = "'" + secret.replace("'", "''") + "'"
    sql = "SELECT 'CREATE ROLE reka LOGIN' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='reka')\n\\gexec\n"
    sql += 'ALTER ROLE reka PASSWORD ' + q + ';\n'
    sql += "SELECT 'CREATE DATABASE reka OWNER reka' WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname='reka')\n\\gexec\n"
    subprocess.run(['runuser', '-u', 'postgres', '--', 'psql', '--no-psqlrc', '--set', 'ON_ERROR_STOP=1'], input=sql, text=True, check=True, stdout=subprocess.DEVNULL)
    print("PostgreSQL role and database created successfully.")


if __name__ == "__main__":
    main()

