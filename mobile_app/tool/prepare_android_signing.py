#!/usr/bin/env python3
"""Prepare private local Android signing material without overwriting an existing key."""
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess


def main():
    app = Path(__file__).resolve().parents[1]
    folder = app.parent / '.secrets' / 'android'
    folder.mkdir(parents=True, mode=0o700, exist_ok=True)
    keystore = folder / 'reka-upload.jks'
    credentials = folder / 'signing.json'
    properties = app / 'android' / 'key.properties'
    if properties.exists():
        print('Existing Android signing configuration preserved.')
        return
    if keystore.exists() != credentials.exists():
        raise SystemExit('Signing material is incomplete; restore its matching private backup before continuing.')
    os.umask(0o077)
    if credentials.exists():
        saved = json.loads(credentials.read_text())
    else:
        tool = shutil.which('keytool')
        if tool is None:
            raise SystemExit('Install a JDK containing keytool first.')
        saved = {'storePassword': secrets.token_urlsafe(36), 'keyPassword': secrets.token_urlsafe(36), 'keyAlias': 'reka-upload'}
        env = os.environ.copy()
        env['REKA_SIGN_STORE_PASSWORD'] = saved['storePassword']
        env['REKA_SIGN_KEY_PASSWORD'] = saved['keyPassword']
        result = subprocess.run([tool, '-genkeypair', '-keystore', str(keystore), '-storetype', 'JKS',
            '-storepass:env', 'REKA_SIGN_STORE_PASSWORD', '-keypass:env', 'REKA_SIGN_KEY_PASSWORD',
            '-alias', saved['keyAlias'], '-keyalg', 'RSA', '-keysize', '4096', '-validity', '10000',
            '-dname', 'CN=Reka Android, OU=Mobile, O=Reka, C=IN', '-noprompt'], env=env, capture_output=True)
        if result.returncode:
            keystore.unlink(missing_ok=True)
            raise SystemExit('Android key generation failed; verify the local JDK installation.')
        with credentials.open('x') as stream:
            json.dump(saved, stream, indent=2)
            stream.write('\n')
    with properties.open('x') as stream:
        stream.write('storeFile=' + str(keystore.resolve()) + '\n')
        for name in ('storePassword', 'keyPassword', 'keyAlias'):
            stream.write(name + '=' + saved[name] + '\n')
    for path in (keystore, credentials, properties):
        path.chmod(0o600)
    print('Private Android release signing configured. Back up .secrets/android securely before publishing.')


if __name__ == '__main__':
    main()
