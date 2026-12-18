# Rails testing and benchmarking

Generate a disposable Rails blog with the fixture generator adapted from
Roundhouse. Run these commands from the ORuby checkout using MRI with Rails installed.

```sh
scripts/create-blog
cd tmp/rails/blog
bin/rails db:prepare
bin/rails test
bin/rails server
```

The fixture includes articles, nested comments, validations, HTML views, Turbo
broadcasts and seed data. Use the same database and requests for comparisons
between MRI and ORuby runtimes.

Pass another application name to create a separate fixture, or set
`RAILS_NEW_VERSION` to pin an installed Rails version. The generator refuses
to overwrite an existing application. Generated applications live under
`tmp/rails/`, which is ignored by Git.
