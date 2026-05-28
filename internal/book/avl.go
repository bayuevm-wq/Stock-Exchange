package book

import (
	"container/list"
)

type Limit struct {
	Price         float64
	TotalQuantity float64
	Orders        *list.List // List of *model.Order
}

func NewLimit(price float64) *Limit {
	return &Limit{
		Price:         price,
		TotalQuantity: 0,
		Orders:        list.New(),
	}
}

type AVLNode struct {
	Price       float64
	Limit       *Limit
	Height      int
	Left, Right *AVLNode
}

type AVLTree struct {
	Root *AVLNode
}

func NewAVLTree() *AVLTree {
	return &AVLTree{}
}

func (t *AVLTree) Height() int {
	return t.height(t.Root)
}

func (t *AVLTree) height(n *AVLNode) int {
	if n == nil {
		return 0
	}
	return n.Height
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (t *AVLTree) updateHeight(n *AVLNode) {
	n.Height = 1 + max(t.height(n.Left), t.height(n.Right))
}

func (t *AVLTree) getBalance(n *AVLNode) int {
	if n == nil {
		return 0
	}
	return t.height(n.Left) - t.height(n.Right)
}

func (t *AVLTree) rotateRight(y *AVLNode) *AVLNode {
	x := y.Left
	T2 := x.Right

	x.Right = y
	y.Left = T2

	t.updateHeight(y)
	t.updateHeight(x)

	return x
}

func (t *AVLTree) rotateLeft(x *AVLNode) *AVLNode {
	y := x.Right
	T2 := y.Left

	y.Left = x
	x.Right = T2

	t.updateHeight(x)
	t.updateHeight(y)

	return y
}

func (t *AVLTree) Insert(price float64, limit *Limit) {
	t.Root = t.insert(t.Root, price, limit)
}

func (t *AVLTree) insert(node *AVLNode, price float64, limit *Limit) *AVLNode {
	if node == nil {
		return &AVLNode{Price: price, Limit: limit, Height: 1}
	}

	if price < node.Price {
		node.Left = t.insert(node.Left, price, limit)
	} else if price > node.Price {
		node.Right = t.insert(node.Right, price, limit)
	} else {
		// Price already exists; update limit reference
		node.Limit = limit
		return node
	}

	t.updateHeight(node)
	balance := t.getBalance(node)

	// Left Left Case
	if balance > 1 && price < node.Left.Price {
		return t.rotateRight(node)
	}

	// Right Right Case
	if balance < -1 && price > node.Right.Price {
		return t.rotateLeft(node)
	}

	// Left Right Case
	if balance > 1 && price > node.Left.Price {
		node.Left = t.rotateLeft(node.Left)
		return t.rotateRight(node)
	}

	// Right Left Case
	if balance < -1 && price < node.Right.Price {
		node.Right = t.rotateRight(node.Right)
		return t.rotateLeft(node)
	}

	return node
}

func (t *AVLTree) Remove(price float64) {
	t.Root = t.remove(t.Root, price)
}

func (t *AVLTree) remove(node *AVLNode, price float64) *AVLNode {
	if node == nil {
		return nil
	}

	if price < node.Price {
		node.Left = t.remove(node.Left, price)
	} else if price > node.Price {
		node.Right = t.remove(node.Right, price)
	} else {
		// Node with only one child or no child
		if node.Left == nil || node.Right == nil {
			var temp *AVLNode
			if node.Left != nil {
				temp = node.Left
			} else {
				temp = node.Right
			}

			if temp == nil {
				// No child case
				node = nil
			} else {
				// One child case
				*node = *temp
			}
		} else {
			// Node with two children: Get the inorder successor (smallest in the right subtree)
			temp := t.minNode(node.Right)
			node.Price = temp.Price
			node.Limit = temp.Limit
			node.Right = t.remove(node.Right, temp.Price)
		}
	}

	if node == nil {
		return nil
	}

	t.updateHeight(node)
	balance := t.getBalance(node)

	// Left Left Case
	if balance > 1 && t.getBalance(node.Left) >= 0 {
		return t.rotateRight(node)
	}

	// Left Right Case
	if balance > 1 && t.getBalance(node.Left) < 0 {
		node.Left = t.rotateLeft(node.Left)
		return t.rotateRight(node)
	}

	// Right Right Case
	if balance < -1 && t.getBalance(node.Right) <= 0 {
		return t.rotateLeft(node)
	}

	// Right Left Case
	if balance < -1 && t.getBalance(node.Right) > 0 {
		node.Right = t.rotateRight(node.Right)
		return t.rotateLeft(node)
	}

	return node
}

func (t *AVLTree) Search(price float64) *Limit {
	n := t.search(t.Root, price)
	if n == nil {
		return nil
	}
	return n.Limit
}

func (t *AVLTree) search(node *AVLNode, price float64) *AVLNode {
	if node == nil || node.Price == price {
		return node
	}
	if price < node.Price {
		return t.search(node.Left, price)
	}
	return t.search(node.Right, price)
}

func (t *AVLTree) Min() *Limit {
	if t.Root == nil {
		return nil
	}
	return t.minNode(t.Root).Limit
}

func (t *AVLTree) minNode(node *AVLNode) *AVLNode {
	current := node
	for current.Left != nil {
		current = current.Left
	}
	return current
}

func (t *AVLTree) Max() *Limit {
	if t.Root == nil {
		return nil
	}
	return t.maxNode(t.Root).Limit
}

func (t *AVLTree) maxNode(node *AVLNode) *AVLNode {
	current := node
	for current.Right != nil {
		current = current.Right
	}
	return current
}

// InOrder returns limits sorted in ascending order.
func (t *AVLTree) InOrder() []*Limit {
	var limits []*Limit
	t.inOrder(t.Root, &limits)
	return limits
}

func (t *AVLTree) inOrder(node *AVLNode, list *[]*Limit) {
	if node != nil {
		t.inOrder(node.Left, list)
		*list = append(*list, node.Limit)
		t.inOrder(node.Right, list)
	}
}

// InOrderReverse returns limits sorted in descending order.
func (t *AVLTree) InOrderReverse() []*Limit {
	var limits []*Limit
	t.inOrderReverse(t.Root, &limits)
	return limits
}

func (t *AVLTree) inOrderReverse(node *AVLNode, list *[]*Limit) {
	if node != nil {
		t.inOrderReverse(node.Right, list)
		*list = append(*list, node.Limit)
		t.inOrderReverse(node.Left, list)
	}
}
