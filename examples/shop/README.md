# Try it on a sample shop

You need Python and breakmytest. In this folder, open the shop and leave it running:

```sh
python3 shop.py
```

In a second window, save a test that only looks at the status. It is rejected, and you see why:

```sh
breakmytest save weak.json
```

Save one without any checks. breakmytest writes them from the real answer, proves them, and accepts:

```sh
breakmytest save strong.json
breakmytest run
```

Now stop the shop, open it with a bug, and run the test again:

```sh
python3 shop.py --bug
```

```console
$ breakmytest run
FAILED    create a user
  step    POST /users
  wrong   json.role is "guest", not "admin"
1 of 1 test failed. Find out whether the software is wrong before you change a test.
```

The weak test would still have passed.
