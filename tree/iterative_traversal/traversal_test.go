package iterative_traversal

import (
	"math/rand"
	"reflect"
	"testing"
)

var traversals = []struct {
	name string
	run  func(*TreeNode) []int
}{
	{"preorder", preorderTraversal},
	{"inorder", inorderTraversal},
	{"postorder", postorderTraversal},
}

func TestTraversals(t *testing.T) {
	for _, tt := range []struct {
		name string
		root *TreeNode
		want [3][]int
	}{
		{"empty", nil, [3][]int{{}, {}, {}}},
		{"leaf", &TreeNode{Val: 7}, [3][]int{{7}, {7}, {7}}},
		{"asymmetric", &TreeNode{Val: 1, Left: &TreeNode{Val: 2, Right: &TreeNode{Val: 4}}, Right: &TreeNode{Val: 3}}, [3][]int{{1, 2, 4, 3}, {2, 4, 1, 3}, {4, 2, 3, 1}}},
		{"complete", &TreeNode{Val: 1, Left: &TreeNode{Val: 2, Left: &TreeNode{Val: 4}, Right: &TreeNode{Val: 5}}, Right: &TreeNode{Val: 3, Left: &TreeNode{Val: 6}, Right: &TreeNode{Val: 7}}}, [3][]int{{1, 2, 4, 5, 3, 6, 7}, {4, 2, 5, 1, 6, 3, 7}, {4, 5, 2, 6, 7, 3, 1}}},
		{"duplicates", &TreeNode{Val: 2, Left: &TreeNode{Val: 2}, Right: &TreeNode{Val: 2}}, [3][]int{{2, 2, 2}, {2, 2, 2}, {2, 2, 2}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := snapshot(tt.root)
			for i, traversal := range traversals {
				got := traversal.run(tt.root)
				if !reflect.DeepEqual(got, tt.want[i]) {
					t.Errorf("%s = %v, want %v", traversal.name, got, tt.want[i])
				}
				assertUnchanged(t, before)
			}
		})
	}
}

func snapshot(root *TreeNode) map[*TreeNode]TreeNode {
	before := map[*TreeNode]TreeNode{}
	stack := []*TreeNode{root}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node == nil {
			continue
		}
		before[node] = *node
		stack = append(stack, node.Left, node.Right)
	}
	return before
}

func assertUnchanged(t *testing.T, before map[*TreeNode]TreeNode) {
	t.Helper()
	for node, want := range before {
		if *node != want {
			t.Fatal("traversal changed a node value or child pointer")
		}
	}
}

func TestAgainstRecursiveReference(t *testing.T) {
	rng := rand.New(rand.NewSource(14494145))
	var generate func(int) *TreeNode
	generate = func(depth int) *TreeNode {
		if depth == 0 || rng.Intn(4) == 0 {
			return nil
		}
		return &TreeNode{Val: rng.Intn(7) - 3, Left: generate(depth - 1), Right: generate(depth - 1)}
	}
	for trial := 0; trial < 500; trial++ {
		root := generate(8)
		want := [3][]int{{}, {}, {}}
		var reference func(*TreeNode)
		reference = func(node *TreeNode) {
			if node == nil {
				return
			}
			want[0] = append(want[0], node.Val)
			reference(node.Left)
			want[1] = append(want[1], node.Val)
			reference(node.Right)
			want[2] = append(want[2], node.Val)
		}
		reference(root)
		before := snapshot(root)
		for i, traversal := range traversals {
			if got := traversal.run(root); !reflect.DeepEqual(got, want[i]) {
				t.Fatalf("trial %d %s: got %v want %v", trial, traversal.name, got, want[i])
			}
			assertUnchanged(t, before)
		}
	}
}

func TestDeepChains(t *testing.T) {
	const size = 100000
	for _, left := range []bool{true, false} {
		var root *TreeNode
		for value := size - 1; value >= 0; value-- {
			node := &TreeNode{Val: value}
			if left {
				node.Left = root
			} else {
				node.Right = root
			}
			root = node
		}
		before := snapshot(root)
		for i, traversal := range traversals {
			got := traversal.run(root)
			if len(got) != size {
				t.Fatalf("%s length %d", traversal.name, len(got))
			}
			for j, value := range got {
				want := j
				if i == 2 || i == 1 && left {
					want = size - 1 - j
				}
				if value != want {
					t.Fatalf("left=%v %s at %d: %d want %d", left, traversal.name, j, value, want)
				}
			}
			assertUnchanged(t, before)
		}
	}
}
