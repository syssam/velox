package main

import "testing"

// TestViaEdges reads two edge.Via fields: User.published, the user's posts
// narrowed by the Via's Where to published ones (Ada's Beta is a draft),
// and Post.authorPosts, the posts of the post's author, through User. Each
// is one statement for the page, and its count one more, under the scope
// of org 1.
func TestViaEdges(t *testing.T) {
	s := newServer(t)
	s.do(t, request{
		org:   "1",
		query: `{ users { edges { node { name published { totalCount edges { node { title } } } } } } }`,
		want: `{"data": {"users": {"edges": [
			{"node": {"name": "Ada", "published": {"totalCount": 1, "edges": [{"node": {"title": "Alpha"}}]}}},
			{"node": {"name": "Brian", "published": {"totalCount": 1, "edges": [{"node": {"title": "Gamma"}}]}}},
			{"node": {"name": "Chen", "published": {"totalCount": 1, "edges": [{"node": {"title": "Delta"}}]}}}
		]}}}`,
		stmts: []string{
			`SELECT "author_id", COUNT(*) FROM "posts" WHERE "author_id" IN (?, ?, ?, ?) AND "status" = ? AND "org_id" = ? GROUP BY "author_id" [1 2 3 3 published 1]`,
			`SELECT "id", "author_id", "title" FROM (SELECT "id", "author_id", "title", ROW_NUMBER() OVER (PARTITION BY "author_id" ORDER BY "id") AS "vx_rn" FROM "posts" WHERE "author_id" IN (?, ?, ?, ?) AND "status" = ? AND "org_id" = ?) AS "vx" WHERE "vx_rn" <= ? ORDER BY "vx_rn" [1 2 3 3 published 1 101]`,
			`SELECT "id", "name" FROM "users" ORDER BY "id" LIMIT 101 []`,
		},
	})
	s.do(t, request{
		org:   "1",
		query: `{ posts(first: 2) { edges { node { title authorPosts { edges { node { title } } } } } } }`,
		want: `{"data": {"posts": {"edges": [
			{"node": {"title": "Alpha", "authorPosts": {"edges": [{"node": {"title": "Alpha"}}, {"node": {"title": "Beta"}}]}}},
			{"node": {"title": "Beta", "authorPosts": {"edges": [{"node": {"title": "Alpha"}}, {"node": {"title": "Beta"}}]}}}
		]}}}`,
		stmts: []string{
			`SELECT "id", "author_id", "title" FROM "posts" WHERE "org_id" = ? ORDER BY "id" LIMIT 3 [1]`,
			`SELECT "id", "author_id", "title", "vx_owner" FROM (SELECT "posts"."id", "posts"."author_id", "posts"."title", "vx_j"."id" AS "vx_owner", ROW_NUMBER() OVER (PARTITION BY "vx_j"."id" ORDER BY "posts"."id") AS "vx_rn" FROM "posts" JOIN "users" AS "vx_j" ON "vx_j"."id" = "posts"."author_id" WHERE "vx_j"."id" IN (?) AND "posts"."org_id" = ?) AS "vx" WHERE "vx_rn" <= ? ORDER BY "vx_rn" [1 1 101]`,
		},
	})
}
