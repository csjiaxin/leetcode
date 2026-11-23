package iterative_traversal

// TreeNode 表示二叉树节点；左右孩子可以为空。
type TreeNode struct {
	Val         int
	Left, Right *TreeNode
}

// traversalOrder 决定访问根节点相对于左右子树的先后顺序。
type traversalOrder uint8

const (
	preorder  traversalOrder = iota // 前序：根 → 左 → 右。
	inorder                         // 中序：左 → 根 → 右。
	postorder                       // 后序：左 → 右 → 根。
)

// task 是一条待办任务，而不只是一个待访问的节点。
type task struct {
	node  *TreeNode
	visit bool // false：展开子树；true：只输出当前节点，不再展开。
}

// traverse 用显式任务栈模拟递归，不修改树的值或指针。
// 输入为普通二叉树，不含环或共享子节点；order 由三个入口传入合法值。
// 时间 O(n)，辅助栈 O(h)，输出另占 O(n)。
func traverse(root *TreeNode, order traversalOrder) []int {
	result := []int{}             // 空树也返回非 nil 的空切片。
	stack := []task{{node: root}} // visit 默认 false，从“展开根子树”开始。
	for len(stack) > 0 {
		// 弹出栈顶：先复制任务，再清除底层数组引用，最后缩短切片。
		last := len(stack) - 1
		current := stack[last]
		stack[last] = task{} // 只清除栈记录，不会清空或修改树节点。
		stack = stack[:last]
		node := current.node
		if node == nil {
			continue // 空子树无需处理，允许统一压入左右孩子。
		}
		if current.visit {
			// 到达真正的访问时机：只输出，不再安排孩子，否则会重复展开。
			result = append(result, node.Val)
			continue
		}

		// 展开任务不直接输出，而是拆成“展开左、展开右、访问根”三个动作。
		// visit 表示任务类型，不是全局 visited：同一节点会先展开、后访问。
		left := task{node: node.Left}
		right := task{node: node.Right}
		self := task{node: node, visit: true}
		// 栈后进先出，所以按照目标执行顺序的反序压栈。
		switch order {
		case preorder: // 执行根、左、右：先压右，最后压根的访问任务。
			stack = append(stack, right, left, self)
		case inorder: // 执行左、根、右：根等待整棵左子树处理完。
			stack = append(stack, right, self, left)
		case postorder: // 执行左、右、根：根在栈中等待两棵子树处理完。
			stack = append(stack, self, right, left)
		}
	}
	return result
}

// preorderTraversal：前序遍历，只需选择对应顺序，主循环完全复用。
// https://leetcode.com/problems/binary-tree-preorder-traversal/
func preorderTraversal(root *TreeNode) []int {
	return traverse(root, preorder)
}

// inorderTraversal：中序遍历。
// https://leetcode.com/problems/binary-tree-inorder-traversal/
func inorderTraversal(root *TreeNode) []int {
	return traverse(root, inorder)
}

// postorderTraversal：后序遍历。
// https://leetcode.com/problems/binary-tree-postorder-traversal/
func postorderTraversal(root *TreeNode) []int {
	// return traverse(root, postorder)
	type task struct {
		node  *TreeNode
		visit bool
	}
	result := []int{}
	stack := []task{{root, false}}
	for len(stack) > 0 {
		last := len(stack) - 1

		current := stack[last]
		stack = stack[:last]

		if current.node == nil {
			continue
		}
		if current.visit {
			result = append(result, current.node.Val)
			continue
		} else {
			stack = append(stack, task{current.node, true}, task{current.node.Right, false}, task{current.node.Left, false})
		}
	}
	return result
}
