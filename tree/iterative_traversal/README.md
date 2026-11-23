# 非递归二叉树遍历：一个模板实现 Preorder / Inorder / Postorder

[返回树目录](../readme.md) · [二叉树基础与 BST](../fundamentals/README.md) · [实现](traversal.go) · [测试](traversal_test.go)

## 1. 三种遍历，差别只有“何时访问根”

这里的“访问”指将当前节点的值加入结果；“遍历子树”则是一组尚未完成的任务。

| 顺序 | 访问顺序 | LeetCode |
| --- | --- | --- |
| 前序 Preorder | 根 → 左 → 右 | [144. 二叉树的前序遍历](https://leetcode.com/problems/binary-tree-preorder-traversal/) |
| 中序 Inorder | 左 → 根 → 右 | [94. 二叉树的中序遍历](https://leetcode.com/problems/binary-tree-inorder-traversal/) |
| 后序 Postorder | 左 → 右 → 根 | [145. 二叉树的后序遍历](https://leetcode.com/problems/binary-tree-postorder-traversal/) |

本目录三种算法共用 `traverse`，入口函数只传入不同顺序。实现中没有递归调用，不依赖仓库其他包，不修改树的值或连接。输入假设为普通二叉树，不包含环或共享子节点。

## 2. 核心：把递归调用拆成两类显式任务

递归代码不仅需要记住节点，还隐含了“回来后继续执行哪一步”。用任务栈把这些动作写出来：

```text
task{node: x, visit: false}：展开以 x 为根的子树，安排后续动作
task{node: x, visit: true} ：真正访问 x，将 x.Val 加入结果
```

这里 `visit` 不是“这个节点以前访问过吗”，而是“这条栈记录要执行什么动作”。同一节点有一条展开任务和一条访问任务；不能把它误写成全局 visited 集合。空节点任务直接跳过。

### 统一模板

```go
// 二叉树节点；左右孩子可以为空。
type TreeNode struct {
    Val int
    Left, Right *TreeNode
}

// 遍历顺序决定何时访问根节点。
type traversalOrder uint8
const (
    preorder traversalOrder = iota // 根 → 左 → 右。
    inorder                       // 左 → 根 → 右。
    postorder                     // 左 → 右 → 根。
)

// 同一节点先有展开任务，再有访问任务；visit 不是全局 visited 标记。
type task struct {
    node *TreeNode
    visit bool // false：展开子树；true：只输出当前节点，不再展开。
}

// 用显式栈模拟递归，不修改树。order 由下方三个入口传入合法值。
// 时间 O(n)，辅助栈 O(h)，输出另占 O(n)。
func traverse(root *TreeNode, order traversalOrder) []int {
    result := []int{} // 空树返回非 nil 的空切片。
    stack := []task{{node: root}} // visit 默认 false，先展开根子树。
    for len(stack) > 0 {
        // 弹栈：先复制任务，再清除旧引用，最后缩短切片。
        last := len(stack)-1
        current := stack[last]
        stack[last] = task{} // 只清除栈记录，不会修改树节点。
        stack = stack[:last]
        node := current.node
        if node == nil { continue } // 空子树直接跳过。
        if current.visit {
            // 真正访问时只输出；必须 continue，避免再次展开同一节点。
            result = append(result, node.Val)
            continue
        }

        // 展开时不输出，而是安排“左子树、右子树、访问根”三个动作。
        left := task{node: node.Left}
        right := task{node: node.Right}
        self := task{node: node, visit: true}
        // 后进先出：将期望的执行顺序倒过来压栈。
        switch order {
        case preorder: // 根先执行，因此访问根的任务最后压栈。
            stack = append(stack, right, left, self)
        case inorder: // 左子树完成后访问根，再处理右子树。
            stack = append(stack, right, self, left)
        case postorder: // 根先压在下面，等待左右子树都处理完。
            stack = append(stack, self, right, left)
        }
    }
    return result
}

// 三个入口仅选择不同顺序，共用全部遍历逻辑。
func preorderTraversal(root *TreeNode) []int { return traverse(root, preorder) }
func inorderTraversal(root *TreeNode) []int { return traverse(root, inorder) }
func postorderTraversal(root *TreeNode) []int { return traverse(root, postorder) }
```

`order` 是内部枚举，只由上面三个合法入口传入。独立提交时复制模板与目标题入口，省略 package 声明；平台已有 TreeNode 时不要重复定义。实现文件还包含复杂度和链接注释。

## 3. 唯一需要改变的地方：倒序压栈

栈是后进先出（LIFO）。`append(stack, A, B, C)` 后，先执行 C，再 B，最后 A。

| 目标执行顺序 | 实际压栈顺序（左边先压，右边在栈顶） |
| --- | --- |
| 前序：根、左、右 | 展开右、展开左、访问根 |
| 中序：左、根、右 | 展开右、访问根、展开左 |
| 后序：左、右、根 | 访问根、展开右、展开左 |

不必分别记三种不同算法，也不必先求“根右左”再反转成后序。只要先写访问顺序，再逆序压栈。

## 4. 用同一棵树对照

```text
        1
       / \
      2   3
       \
        4

前序：1, 2, 4, 3
中序：2, 4, 1, 3
后序：4, 2, 3, 1
```

以后序为例，记 `E(x)` 为展开，`V(x)` 为访问，栈右端为栈顶：

| 操作 | 栈（栈底 → 栈顶，省略空任务） | 输出 |
| --- | --- | --- |
| 初始 | E(1) | [] |
| 展开 1 | V(1), E(3), E(2) | [] |
| 展开 2 | V(1), E(3), V(2), E(4) | [] |
| 展开 4 | V(1), E(3), V(2), V(4) | [] |
| 访问 4、2 | V(1), E(3) | [4,2] |
| 展开并访问 3 | V(1) | [4,2,3] |
| 访问 1 | 空 | [4,2,3,1] |

根的访问任务在栈中等待，左右子树完成后它才到达栈顶，这就是递归“返回后再处理”的显式表示。

## 5. 正确性、复杂度与边界

**不变量**：从栈顶向下执行所有待办任务，恰好得到尚未输出的遍历后缀。展开子树时，只把它替换成该遍历规定的三个动作，并按逆序入栈；执行访问任务时恰好输出一个值。因此每个节点访问一次，顺序与递归定义一致。

- 时间 O(n)：每个非空节点展开一次、访问一次，空孩子任务总数也是 O(n)。
- 辅助栈 O(h)：只保留当前下探路径及每层常数个待办任务；平衡树 O(log n)，退化链最坏 O(n)。输出另占 O(n)。
- 非递归避免依赖函数调用栈，但不代表不需要保存遍历状态，也不代表 O(1) 空间。
- 空树返回非 nil 的空切片；单节点三种结果相同；重复值按节点出现次数全部输出，不按值去重。
- 只输出遍历序列不等于完成树形 DP。若要计算左右子树结果并合并，还需要在任务帧或其他结构中保存返回状态，见[后序与树形 DP](../postorder/readme.md)。

## 6. 与其他迭代写法如何选择？

| 写法 | 特点 | 建议 |
| --- | --- | --- |
| 本文任务标记法 | 三种遍历共用骨架，只改压栈顺序 | 优先用于统一理解与实现 |
| 普通前序栈 | 弹出就访问，先压右再压左 | 单写前序时更短 |
| 中序左链下探 | 一直压左链，弹出访问，再转右边 | BST 第 k 小、迭代器更常用，见[基础指南](../fundamentals/README.md) |
| 后序 lastVisited | 根据上次完成的子树决定是否处理右子树 | 可省显式访问任务，但分支更复杂 |
| Morris 遍历 | 临时修改线索并恢复，追求 O(1) 辅助空间 | 不是本模板；需要证明恢复，谨慎处理提前退出 |

练习：[144 前序](https://leetcode.com/problems/binary-tree-preorder-traversal/) → [94 中序](https://leetcode.com/problems/binary-tree-inorder-traversal/) → [145 后序](https://leetcode.com/problems/binary-tree-postorder-traversal/)。然后比较 [230 BST 第 k 小](https://leetcode.com/problems/kth-smallest-element-in-a-bst/) 与 [173 BST 迭代器](https://leetcode.com/problems/binary-search-tree-iterator/)，理解为何中序左链模板适合暂停和恢复。

## 7. 本地验证

```sh
go test ./tree/iterative_traversal -count=1 -cover
```

测试包含空树、单节点、完整树、不对称树、重复值、左右退化链，小树与递归参考逐项对照，以及深链验证。递归仅用于测试小树的独立参考，实际三个入口均为迭代实现；另检查遍历后节点值与左右连接未被改变。
