export fn add(a: int, b: int) int = {
	return a + b;
};

export fn sum(n: int) int = {
	let s = 0;
	for (let i = 0; i < n; i += 1) {
		s += i;
	};
	return s;
};

export fn add_u8(a: u8, b: u8) u8 = {
	return a + b;
};

export fn add_u16(a: u16, b: u16) u16 = {
	return a + b;
};

let global_data: int = 3;
let global_bss: int = 0;

export fn get_global_data() int = global_data;
export fn get_global_bss() int = global_bss;
